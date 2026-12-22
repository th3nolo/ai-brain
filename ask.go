package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

// The question client has no database handle. It runs as a normal API user.
// Query results and credentials stay out of the planner request.
type analyst struct {
	client             *http.Client
	base, token, model string
	verified           bool
}

func ask(addr, socket, model, question string, verified bool) error {
	token, err := bufio.NewReader(io.LimitReader(os.Stdin, 128)).ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}
	token = strings.TrimSpace(token)
	if !bearer.MatchString(token) {
		return errors.New("supply one Wallcheck bearer token on standard input")
	}
	transport := &http.Transport{Proxy: nil}
	if socket != "" {
		// Send only API requests over the service socket. Never reuse its
		// credential-bearing connection for a separate model process.
		addr = "wallcheck.local"
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			var d net.Dialer
			switch address {
			case "wallcheck.local:80":
				return d.DialContext(ctx, "unix", socket)
			case "127.0.0.1:11434":
				return d.DialContext(ctx, "tcp", address)
			default:
				return nil, errors.New("unexpected destination")
			}
		}
	}
	client := &http.Client{
		Transport:     transport,
		Timeout:       60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	agent := analyst{client: client, base: "http://" + addr + "/v1/analytics", token: token, model: model, verified: verified}
	result, err := agent.answer(question)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err == nil {
		fmt.Println(string(data))
	}
	return err
}

func (a analyst) send(path string, body any, out any) error {
	method := http.MethodGet
	var payload []byte
	if body != nil {
		method = http.MethodPost
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	url := a.base + path
	if path == "/api/chat" {
		url = "http://127.0.0.1:11434/api/chat"
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	if path != "/api/chat" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s returned HTTP %d", path, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (128<<10)+1))
	if err != nil {
		return err
	}
	if len(data) > 128<<10 {
		return errors.New("response too large")
	}
	return json.Unmarshal(data, out)
}

func (a analyst) answer(question string) (queryResult, error) {
	var answer queryResult
	if len(question) > 512 || strings.TrimSpace(question) == "" {
		return answer, invalid
	}
	body := map[string]any{"question": question}
	// Deterministic mappings take priority. Never let a planner guess a
	// missing business definition or change a recognized request.
	_, parseErr := parseQuestion(question)
	if parseErr == clarify {
		return answer, clarify
	}
	if a.model != "" && parseErr != nil {
		var catalog []struct {
			dataset
			access
		}
		if err := a.send("/catalog", nil, &catalog); err != nil {
			return answer, err
		}
		var available []dataset
		for _, item := range catalog {
			if item.Expires == 0 || len(item.Approved) == 0 {
				continue
			}
			d := item.dataset
			d.Columns = nil
			for _, field := range item.Columns {
				if slices.Contains(item.Approved, field.Name) {
					d.Columns = append(d.Columns, field)
				}
			}
			available = append(available, d)
		}
		if len(available) == 0 {
			return answer, forbidden
		}
		sql, err := a.propose(question, available)
		if err != nil {
			return answer, err
		}
		body = map[string]any{"sql": sql}
	}
	if a.verified {
		body["require_verified"] = true
	}
	err := a.send("/query", body, &answer)
	return answer, err
}

//go:embed guidance/runbook.md
var runbook string

//go:embed guidance/knowledge.md
var knowledge string

const instructions = `Return JSON containing one "sql" string. Return an empty string if the request
cannot be answered exactly. Use only the supplied datasets and reviewed fields.
Grammar: SELECT [dimension, ]COUNT(*) or SUM(minutes) FROM dataset
[WHERE kind = 'file' or 'chat' or 'project'] [GROUP BY dimension] [LIMIT 1..100].
Optional date range for worklog only: WHERE day BETWEEN 'YYYY-MM-DD' AND 'YYYY-MM-DD'
(use AND instead of WHERE after the kind predicate). Both endpoints are inclusive.
Use exactly one metric. SUM(minutes) needs worklog.minutes. Grouping requires
the same dimension in SELECT. Never group by minutes. Groups sort by metric
descending. Email is always masked. No joins, aliases, semicolons or other syntax.
Example: SELECT matter, SUM(minutes) FROM worklog GROUP BY matter LIMIT 5.
Catalog: `

// One repair attempt for invalid output. A refusal or authority error is final.
func (a analyst) propose(question string, available []dataset) (string, error) {
	metadata, err := json.Marshal(available)
	if err != nil {
		return "", err
	}
	prompt := runbook + "\n" + knowledge + "\n" + instructions + string(metadata)
	for range 2 {
		var reply struct {
			Message struct{ Content string }
			Done    bool
		}
		err = a.send("/api/chat", map[string]any{
			"model": a.model, "stream": false,
			"messages": []map[string]string{
				{"role": "system", "content": prompt},
				{"role": "user", "content": question},
			},
			"format":  map[string]any{"type": "object", "properties": map[string]any{"sql": map[string]string{"type": "string"}}, "required": []string{"sql"}, "additionalProperties": false},
			"options": map[string]int{"temperature": 0, "num_predict": 256},
		}, &reply)
		if err != nil {
			return "", err
		}
		var candidate struct{ SQL *string }
		if reply.Done && (&request{body: []byte(reply.Message.Content)}).decode(&candidate) == nil && candidate.SQL != nil {
			if *candidate.SQL == "" {
				return "", errors.New("question outside catalog capabilities")
			}
			if plan, err := parseSQL(*candidate.SQL); err == nil {
				return plan.String(), nil
			}
		}
		prompt += "\nThe previous format was invalid. Follow the SELECT grammar exactly."
	}
	return "", errors.New("model did not return a valid analytical query")
}
