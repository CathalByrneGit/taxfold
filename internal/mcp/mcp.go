// Package mcp serves taxfold to AI agents over the Model Context Protocol
// (JSON-RPC 2.0, one message per line on stdin/stdout).
//
// There is no model inside taxfold: the agent's client brings its own. The
// tools call the same internal/app functions as the CLI and the web app
// (AGENTS.md #10). Agents can read everything and queue classification
// changes, but cannot apply or discard the queue or change settings: those
// stay with the person (AGENTS.md #6).
package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/CathalByrneGit/taxfold/internal/app"
)

// ProtocolVersion is the newest MCP revision this server implements.
const ProtocolVersion = "2025-06-18"

// supported lists the revisions this server can speak, newest first. The
// tools-only subset used here is the same in all of them.
var supported = []string{ProtocolVersion, "2025-03-26", "2024-11-05"}

// maxMessage bounds one incoming line, so a runaway client cannot exhaust memory.
const maxMessage = 4 << 20

const instructions = `taxfold organises a person's Irish tax records and computes what they need to file. It is not tax advice: every result carries the notice "Prepared by taxfold. Not tax advice. Check figures before filing." Repeat it when you present figures.

How to work with it:
- Start with list_years and get_report. Use explain_figure to show the records and rules behind any figure.
- Items under "flags" need a human decision. Ask the person; never guess the answer.
- You can suggest a reclassification with queue_kind_change. It is only queued: the person reviews and applies it themselves with "taxfold review apply" or the Review page of the web app. You cannot apply, discard or change settings.
- Account numbers are stored redacted (last four characters) at import.`

// JSON-RPC error codes.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

func invalidParams(format string, a ...any) *rpcError {
	return &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf(format, a...)}
}

// Server answers MCP requests for one profile.
type Server struct {
	a       *app.App
	version string
	log     io.Writer
	tools   []tool
	byName  map[string]*tool
}

// New returns a server for a. version is taxfold's version; log receives
// diagnostics (never stdout, which carries the protocol).
func New(a *app.App, version string, log io.Writer) *Server {
	if log == nil {
		log = io.Discard
	}
	s := &Server{a: a, version: version, log: log}
	s.tools = s.toolList()
	s.byName = make(map[string]*tool, len(s.tools))
	for i := range s.tools {
		s.byName[s.tools[i].Name] = &s.tools[i]
	}
	return s
}

// Serve reads requests from r and writes responses to w until r ends.
func (s *Server) Serve(r io.Reader, w io.Writer) error {
	br := bufio.NewReaderSize(r, 64<<10)
	bw := bufio.NewWriter(w)
	for {
		line, tooLong, err := readLine(br)
		var resp *response
		switch {
		case tooLong:
			resp = &response{JSONRPC: "2.0", ID: json.RawMessage("null"),
				Error: &rpcError{Code: codeInvalidRequest, Message: fmt.Sprintf("message over %d bytes", maxMessage)}}
		case len(bytes.TrimSpace(line)) > 0:
			resp = s.handle(line)
		}
		if resp != nil {
			if werr := s.write(bw, resp); werr != nil {
				return werr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// write sends one response line and flushes it.
func (s *Server) write(bw *bufio.Writer, resp *response) error {
	b, err := json.Marshal(resp)
	if err != nil {
		fmt.Fprintf(s.log, "mcp: encode: %v\n", err)
		b, _ = json.Marshal(response{JSONRPC: "2.0", ID: resp.ID,
			Error: &rpcError{Code: codeInternal, Message: "could not encode result"}})
	}
	bw.Write(b)
	bw.WriteByte('\n')
	return bw.Flush()
}

// readLine returns one line without its newline. A line over maxMessage is
// read to its end and discarded, and tooLong is set.
func readLine(br *bufio.Reader) (line []byte, tooLong bool, err error) {
	var buf []byte
	for {
		chunk, err := br.ReadSlice('\n')
		if !tooLong && len(buf)+len(chunk) > maxMessage {
			tooLong, buf = true, nil
		}
		if !tooLong {
			buf = append(buf, chunk...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return bytes.TrimRight(buf, "\r\n"), tooLong, err
	}
}

// handle answers one message. It returns nil for notifications.
func (s *Server) handle(line []byte) *response {
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		if bytes.HasPrefix(bytes.TrimSpace(line), []byte("[")) {
			return &response{JSONRPC: "2.0", ID: json.RawMessage("null"),
				Error: &rpcError{Code: codeInvalidRequest, Message: "batches are not supported"}}
		}
		return &response{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &rpcError{Code: codeParse, Message: "parse error: " + err.Error()}}
	}
	notification := len(req.ID) == 0
	if req.JSONRPC != "2.0" || req.Method == "" {
		if notification {
			return nil
		}
		return &response{JSONRPC: "2.0", ID: req.ID,
			Error: &rpcError{Code: codeInvalidRequest, Message: `want "jsonrpc": "2.0" and a method`}}
	}
	result, err := s.dispatch(req)
	if notification {
		if err != nil {
			fmt.Fprintf(s.log, "mcp: notification %s: %v\n", req.Method, err)
		}
		return nil
	}
	if err != nil {
		var re *rpcError
		if !errors.As(err, &re) {
			re = &rpcError{Code: codeInternal, Message: err.Error()}
		}
		return &response{JSONRPC: "2.0", ID: req.ID, Error: re}
	}
	return &response{JSONRPC: "2.0", ID: req.ID, Result: result}
}

func (s *Server) dispatch(req request) (any, error) {
	switch req.Method {
	case "initialize":
		return s.initialize(req.Params)
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return s.listTools(), nil
	case "tools/call":
		return s.callTool(req.Params)
	case "notifications/initialized", "notifications/cancelled":
		return nil, nil
	}
	return nil, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + req.Method}
}

func (s *Server) initialize(params json.RawMessage) (any, error) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, invalidParams("initialize: %v", err)
		}
	}
	version := ProtocolVersion
	for _, v := range supported {
		if v == p.ProtocolVersion {
			version = v
		}
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": "taxfold", "title": "taxfold", "version": s.version},
		"instructions":    instructions,
	}, nil
}

func (s *Server) listTools() any {
	out := make([]map[string]any, 0, len(s.tools))
	for _, t := range s.tools {
		out = append(out, map[string]any{
			"name":        t.Name,
			"title":       t.Title,
			"description": t.Description,
			"inputSchema": t.Input,
			"annotations": t.annotations(),
		})
	}
	return map[string]any{"tools": out}
}

func (s *Server) callTool(params json.RawMessage) (any, error) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, invalidParams("tools/call: %v", err)
	}
	t, ok := s.byName[p.Name]
	if !ok {
		return nil, invalidParams("unknown tool %q", p.Name)
	}
	args := p.Arguments
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	out, err := t.run(args)
	if err != nil {
		var re *rpcError
		if errors.As(err, &re) {
			return nil, re
		}
		// A failure inside the tool is reported to the model, which can
		// correct itself (MCP: tool execution errors use isError).
		return map[string]any{
			"content": []map[string]any{{"type": "text", "text": err.Error()}},
			"isError": true,
		}, nil
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": string(b)}},
		"structuredContent": out,
		"isError":           false,
	}, nil
}
