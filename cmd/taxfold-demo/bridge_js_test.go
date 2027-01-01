//go:build js

package main

import (
	"io"
	"net/http"
	"syscall/js"
	"testing"
	"time"
)

// fakePost stands in for the worker's taxfoldPost and collects what Go sends.
func fakePost(t *testing.T) chan js.Value {
	t.Helper()
	got := make(chan js.Value, 16)
	f := js.FuncOf(func(this js.Value, args []js.Value) any {
		got <- args[0]
		return nil
	})
	js.Global().Set("taxfoldPost", f)
	t.Cleanup(func() { js.Global().Delete("taxfoldPost"); f.Release() })
	return got
}

func bytesOf(b []byte) js.Value {
	a := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(a, b)
	return a
}

func textOf(t *testing.T, buf js.Value) string {
	t.Helper()
	u := js.Global().Get("Uint8Array").New(buf)
	b := make([]byte, u.Get("length").Int())
	js.CopyBytesToGo(b, u)
	return string(b)
}

func next(t *testing.T, got chan js.Value) js.Value {
	t.Helper()
	select {
	case m := <-got:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message from the program")
		return js.Value{}
	}
}

func TestRequestRoundTrip(t *testing.T) {
	got := fakePost(t)
	install(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Seen", r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("X-In"))
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusTeapot)
		w.Write([]byte("got:" + string(b)))
	}))
	t.Cleanup(uninstall)

	js.Global().Call("taxfoldRequest", "r1", "POST", "/api/x?y=1", `{"X-In":"hello"}`, bytesOf([]byte("body!")))
	m := next(t, got)
	if m.Get("type").String() != "response" || m.Get("id").String() != "r1" {
		t.Fatalf("message = %s %s", m.Get("type").String(), m.Get("id").String())
	}
	if s := m.Get("status").Int(); s != http.StatusTeapot {
		t.Errorf("status = %d", s)
	}
	if h := m.Get("headers").Get("x-seen").String(); h != "POST /api/x?y=1 hello" {
		t.Errorf("handler saw %q", h)
	}
	if b := textOf(t, m.Get("body")); b != "got:body!" {
		t.Errorf("body = %q", b)
	}
}

func TestRequestWithoutBody(t *testing.T) {
	got := fakePost(t)
	install(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	t.Cleanup(uninstall)
	js.Global().Call("taxfoldRequest", "r2", "GET", "/api/meta", `{}`, js.Null())
	m := next(t, got)
	if m.Get("status").Int() != http.StatusNoContent || m.Get("body").Get("byteLength").Int() != 0 {
		t.Errorf("status %d, %d bytes", m.Get("status").Int(), m.Get("body").Get("byteLength").Int())
	}
}

func TestSlowRequestDoesNotBlock(t *testing.T) {
	got := fakePost(t)
	release := make(chan struct{})
	install(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-release
		}
		w.Write([]byte(r.URL.Path))
	}))
	t.Cleanup(uninstall)

	js.Global().Call("taxfoldRequest", "slow", "GET", "/slow", `{}`, js.Null())
	js.Global().Call("taxfoldRequest", "fast", "GET", "/fast", `{}`, js.Null())
	if id := next(t, got).Get("id").String(); id != "fast" {
		t.Fatalf("first response was %q, want fast while slow waits", id)
	}
	close(release)
	if id := next(t, got).Get("id").String(); id != "slow" {
		t.Fatalf("second response was %q, want slow", id)
	}
}

func TestPanicIsAnErrorResponse(t *testing.T) {
	got := fakePost(t)
	install(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") }))
	t.Cleanup(uninstall)
	js.Global().Call("taxfoldRequest", "p", "GET", "/", `{}`, js.Null())
	m := next(t, got)
	if m.Get("type").String() != "response" || m.Get("status").Int() != http.StatusInternalServerError {
		t.Fatalf("got %s %d", m.Get("type").String(), m.Get("status").Int())
	}
}
