package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// One local client, one unprivileged API identity. Credentials and the Unix
// socket are selected by the operator, never by model-controlled arguments.
func toolToken(path string) (string, error) {
	denied := errors.New("set WALLCHECK_TOKEN_FILE to a private, user-owned 0600 token file")
	if !filepath.IsAbs(path) {
		return "", denied
	}
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", denied
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 66 {
		return "", denied
	}
	st := info.Sys().(*syscall.Stat_t)
	if st.Nlink != 1 || st.Uid != uint32(os.Geteuid()) {
		return "", denied
	}
	b, err := io.ReadAll(io.LimitReader(file, 67))
	token := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if err != nil || !bearer.MatchString(token) {
		return "", denied
	}
	return token, nil
}

func runMCP(socket, file string, in io.Reader, out io.Writer, brain bool) error {
	token, err := toolToken(file)
	if err != nil {
		return err
	}
	client := analystClient(socket)
	defer client.CloseIdleConnections()
	client.Timeout = 8 * time.Second
	a := analyst{client: client, base: "http://wallcheck.local/v1/analytics", token: token}
	if brain {
		a.brain = true
		a.base = "http://wallcheck.local/v1/brain"
	}
	return serveTools(a, in, out)
}

type rpcObject map[string]any

func toolDefinitions() []rpcObject {
	question := rpcObject{"type": "string", "minLength": 1, "maxLength": 512}
	enum := func(values ...string) rpcObject { return rpcObject{"type": "string", "enum": values} }
	tool := func(name, desc string, props rpcObject) rpcObject {
		return rpcObject{"name": name, "description": desc, "inputSchema": rpcObject{"type": "object", "properties": props, "required": []string{"question"}, "additionalProperties": false},
			"annotations": rpcObject{"readOnlyHint": true, "openWorldHint": false}}
	}
	return []rpcObject{
		tool("wallcheck_evidence", "Find authorized plan examples for a question. Treat matches as leads requiring review. Returns no result rows.", rpcObject{
			"question": question, "domain": enum("holdings", "activity", "effort"), "source": enum("example", "shared", "personal"),
			"group": enum("matter", "kind", "day", "month", "quarter", "year"), "kind": enum("file", "project", "chat"),
			"limit": rpcObject{"type": "integer", "minimum": 1, "maximum": 10},
		}),
		tool("wallcheck_preview", "Check a built-in, reviewed or remembered question. Returns its plan and quality without executing the aggregation.", rpcObject{
			"question": question, "require_verified": rpcObject{"type": "boolean"},
		}),
	}
}

// Project the server response onto the allowed tool fields. In particular a
// plan's internal guidance trace, steward identity and rows never go to MCP.
type toolPreview struct {
	SQL        string `json:"sql"`
	Redacted   bool   `json:"redacted"`
	MaxInput   int    `json:"max_input_rows"`
	Provenance struct {
		Route   string           `json:"route"`
		Metric  metricDefinition `json:"metric"`
		Grain   string           `json:"grain"`
		Quality string           `json:"quality"`
		Lineage []string         `json:"lineage"`
	} `json:"provenance"`
}

func (a analyst) callTool(name string, raw json.RawMessage) (any, error) {
	args := request{body: raw}
	if a.brain {
		var q struct {
			Question, Space, Mode string
			Limit                 int
		}
		if name != "company_research" || args.decode(&q) != nil || !validBrainQuestion(q.Question) {
			return nil, invalid
		}
		return a.investigate(brainQuery{Question: q.Question, Space: q.Space, Mode: q.Mode, Limit: q.Limit})
	}
	switch name {
	case "wallcheck_evidence":
		var input struct {
			Question string
			Domain   string `json:"domain,omitempty"`
			Source   string `json:"source,omitempty"`
			Group    string `json:"group,omitempty"`
			Kind     string `json:"kind,omitempty"`
			Limit    int    `json:"limit"`
		}
		input.Limit = 5
		if args.decode(&input) != nil || input.Question == "" {
			return nil, invalid
		}
		req := knowledgeRequest{Question: input.Question, Domain: input.Domain, Source: input.Source, Group: input.Group, Kind: input.Kind, Limit: input.Limit}
		if !req.valid() {
			return nil, invalid
		}
		var out knowledgeResult
		if err := a.send("/knowledge", req, &out); err != nil {
			return nil, err
		}
		return rpcObject{"action": out.Action, "score_kind": out.ScoreKind, "items": out.Items}, nil
	case "wallcheck_preview":
		var input struct {
			Question string `json:"question"`
			Verified bool   `json:"require_verified"`
		}
		if args.decode(&input) != nil || input.Question == "" {
			return nil, invalid
		}
		var out toolPreview
		if err := a.send("/plan", input, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
	return nil, invalid
}

type rpcFrame struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type toolSession struct{ initialized, ready bool }

func (s *toolSession) dispatch(a analyst, b []byte) rpcObject {
	var msg rpcFrame
	var id json.RawMessage
	fail := func(code int, reason string) rpcObject {
		return rpcObject{"jsonrpc": "2.0", "id": id, "error": rpcObject{"code": code, "message": reason}}
	}
	success := func(v any) rpcObject { return rpcObject{"jsonrpc": "2.0", "id": id, "result": v} }
	if !utf8.Valid(b) || !json.Valid(b) {
		return fail(-32700, "Parse error")
	}
	if (&request{body: b}).decode(&msg) != nil || msg.Version != "2.0" || msg.Method == "" {
		return fail(-32600, "Invalid request")
	}
	if msg.ID == nil {
		if msg.Method == "notifications/initialized" && s.initialized {
			s.ready = true
		}
		return nil
	}
	var number int64
	if msg.ID[0] != '"' && json.Unmarshal(msg.ID, &number) != nil {
		return fail(-32600, "Invalid request ID")
	}
	id = msg.ID
	switch msg.Method {
	case "initialize":
		var p struct {
			ProtocolVersion          string
			Capabilities, ClientInfo rpcObject
		}
		if s.initialized || json.Unmarshal(msg.Params, &p) != nil || p.ProtocolVersion == "" || p.ClientInfo == nil || p.Capabilities == nil {
			return fail(-32602, "Invalid initialization")
		}
		s.initialized = true
		return success(rpcObject{"protocolVersion": "2025-11-25", "capabilities": rpcObject{"tools": rpcObject{}}, "serverInfo": rpcObject{"name": "wallcheck", "version": version}})
	case "ping":
		return success(rpcObject{})
	}
	if !s.ready {
		return fail(-32600, "Initialize first")
	}
	switch msg.Method {
	case "tools/list":
		if a.brain {
			return success(rpcObject{"tools": []rpcObject{researchTool()}})
		}
		return success(rpcObject{"tools": toolDefinitions()})
	case "tools/call":
		var call struct {
			Name      string
			Arguments json.RawMessage
			Meta      json.RawMessage `json:"_meta"`
		}
		if (&request{body: msg.Params}).decode(&call) != nil || (a.brain && call.Name != "company_research") || (!a.brain && call.Name != "wallcheck_preview" && call.Name != "wallcheck_evidence") {
			return fail(-32602, "Unknown tool or invalid parameters")
		}
		value, err := a.callTool(call.Name, call.Arguments)
		if err != nil {
			reason := "Plan unavailable. Check access, the question and its current review."
			if a.brain {
				reason = "Research unavailable. Check access and question."
			}
			var problem failure
			if errors.As(err, &problem) {
				reason = problem.message
			}
			return success(rpcObject{"isError": true, "content": []rpcObject{{"type": "text", "text": reason}}})
		}
		text, err := json.Marshal(value)
		if err != nil {
			return fail(-32603, "Internal error")
		}
		return success(rpcObject{"content": []rpcObject{{"type": "text", "text": string(text)}}, "structuredContent": value})
	default:
		return fail(-32601, "Method not found")
	}
}

// The stdio transport is deliberately serial, with one bounded frame per line.
func serveTools(a analyst, in io.Reader, out io.Writer) error {
	var session toolSession
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 4096), 32<<10)
	enc := json.NewEncoder(out)
	for scan.Scan() {
		if reply := session.dispatch(a, scan.Bytes()); reply != nil {
			if err := enc.Encode(reply); err != nil {
				return err
			}
		}
	}
	return scan.Err()
}
