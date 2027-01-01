//go:build js

package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"syscall/js"
)

// request is the one function the page's worker calls into Go with:
// taxfoldRequest(id, method, path, headersJSON, body). The answer goes back
// through the worker's taxfoldPost as {type:"response", id, status, headers,
// body}, whole, because nothing that streams is available in the demo.
var request js.Func

// install makes h answer requests. It returns at once: a js.FuncOf callback
// must, or the program deadlocks, so every request runs in its own goroutine.
func install(h http.Handler) {
	request = js.FuncOf(func(this js.Value, args []js.Value) any {
		id, method, path, headers := args[0].String(), args[1].String(), args[2].String(), args[3].String()
		// Copy the body now: the worker may reuse the bytes once this returns.
		var body []byte
		if b := args[4]; !b.IsNull() && !b.IsUndefined() {
			body = make([]byte, b.Get("length").Int())
			js.CopyBytesToGo(body, b)
		}
		go respond(h, id, method, path, headers, body)
		return nil
	})
	js.Global().Set("taxfoldRequest", request)
}

// uninstall removes what install added (tests use it).
func uninstall() {
	js.Global().Delete("taxfoldRequest")
	request.Release()
}

// post sends a message to the page through the worker.
func post(msg map[string]any) {
	js.Global().Call("taxfoldPost", js.ValueOf(msg))
}

// recorder collects a handler's answer.
type recorder struct {
	status int
	header http.Header
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }
func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
}
func (r *recorder) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	return r.body.Write(b)
}

func respond(h http.Handler, id, method, path, headersJSON string, body []byte) {
	rec := &recorder{header: http.Header{}}
	func() {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("demo: %s %s panicked: %v", method, path, v)
				rec.header = http.Header{"Content-Type": {"application/json"}}
				rec.status = http.StatusInternalServerError
				rec.body.Reset()
				rec.body.WriteString(`{"error":"Something went wrong in the demo. Choose Start again."}`)
			}
		}()
		var hdr map[string]string
		if err := json.Unmarshal([]byte(headersJSON), &hdr); err != nil {
			hdr = nil
		}
		req, err := http.NewRequest(method, path, bytes.NewReader(body))
		if err != nil {
			rec.status = http.StatusBadRequest
			rec.body.WriteString(`{"error":"bad request"}`)
			return
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		h.ServeHTTP(rec, req)
	}()
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	headers := map[string]any{}
	for k, v := range rec.header {
		headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	buf := js.Global().Get("Uint8Array").New(rec.body.Len())
	js.CopyBytesToJS(buf, rec.body.Bytes())
	post(map[string]any{
		"type":    "response",
		"id":      id,
		"status":  rec.status,
		"headers": headers,
		"body":    buf.Get("buffer"),
	})
}
