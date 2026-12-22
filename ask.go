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
	"strings"
	"time"
)

// The question client has no database handle. It runs as a normal API user.
// Query results and credentials stay out of the planner request.
type analyst struct {
	client             *http.Client
	base, token, model string
	verified           bool
	brain              bool
}

func ask(addr, socket, model, encoder, match, mode, question string, verified, brain bool) error {
	token, err := bufio.NewReader(io.LimitReader(os.Stdin, 128)).ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}
	token = strings.TrimSpace(token)
	if !bearer.MatchString(token) {
		return errors.New("supply one AI Brain bearer token on standard input")
	}
	client := analystClient(socket)
	if socket != "" {
		addr = "wallcheck.local"
	}
	agent := analyst{client: client, base: "http://" + addr + "/v1/analytics", token: token, model: model, verified: verified}
	defer client.CloseIdleConnections()
	var result any
	switch {
	case brain:
		agent.base = "http://" + addr + "/v1/brain"
		result, err = agent.investigate(brainQuery{Question: question, Mode: mode})
	case encoder != "":
		result, err = agent.suggest(question, encoder)
	case match != "":
		result, err = agent.confirm(question, match)
	default:
		result, err = agent.answer(question)
	}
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
	local := path == "/api/chat" || path == "/api/embed"
	if local {
		url = "http://127.0.0.1:11434" + path
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	if !local {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		// Render only known local messages. Never echo an arbitrary response body.
		if !local {
			var problem struct{ Error string }
			if json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&problem) == nil {
				for _, known := range []failure{uncovered, clarify, unsupportedQuestion, unverified, needsReview, tooManyFacts} {
					if resp.StatusCode == known.status && problem.Error == known.message {
						return known
					}
				}
			}
		}
		return fmt.Errorf("%s returned HTTP %d", path, resp.StatusCode)
	}
	limit := 128 << 10
	if path == "/api/embed" {
		limit = 1 << 20
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return err
	}
	if len(data) > limit {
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
	if a.model != "" && parseErr == unsupportedQuestion {
		var b bundle
		if err := a.send("/context", body, &b); err != nil {
			return answer, err
		}
		if b.Exact == "" && !b.Memory {
			sql, err := a.propose(question, b)
			if err != nil {
				return answer, err
			}
			body["proposal"] = sql
			body["revision"] = b.Revision
			body["review_version"] = b.ReviewVersion
		}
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

const instructions = `Return one JSON object with one "sql" string. Return an empty string if the
request cannot be answered exactly. Only use the measure, dataset and dimensions
supplied below. Use SELECT [dimension, ]measure FROM dataset. If grouping, append
GROUP BY the same dimension. Optional filters before grouping may use kind
(file, chat or project) and inclusive UTC day BETWEEN 'YYYY-MM-DD' AND 'YYYY-MM-DD'
where approved. Optionally append LIMIT 1..100. Never return personal identifiers.
Groups rank by descending measure. No aliases or joins. Context follows.
`

func plannerPrompt(b bundle) (string, error) {
	m, ok := metricByID(b.Metric)
	if !ok {
		return "", invalid
	}
	data, err := json.Marshal(b)
	if err != nil {
		return "", err
	}
	return runbook + "\n" + instructions + "Measure: " + m.syntax + "\n" + string(data), nil
}

// One repair attempt for invalid output. A refusal or authority error is final.
func (a analyst) propose(question string, b bundle) (string, error) {
	prompt, err := plannerPrompt(b)
	if err != nil {
		return "", err
	}
	if len(prompt) > maxContextBytes {
		return "", invalid
	}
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
			if plan, err := parseSQL(*candidate.SQL); err == nil && b.allows(plan) {
				return plan.String(), nil
			}
		}
		prompt += "\nThe previous format was invalid. Follow the SELECT grammar exactly."
	}
	return "", errors.New("model did not return a valid analytical query")
}

func analystClient(socket string) *http.Client {
	transport := &http.Transport{Proxy: nil}
	if socket != "" {
		// Send only API requests over the service socket. Never reuse its
		// credential-bearing connection for a separate model process.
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
	return &http.Client{
		Transport:     transport,
		Timeout:       60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
