package main

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunOperationAsyncPollsUntilTerminal(t *testing.T) {
	var polls int32
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/operations/op-async/run", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusAccepted, map[string]any{"uid": "op-async", "status": "Pending"})
	})
	mux.HandleFunc("/api/v1/operations/op-async", func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&polls, 1)
		if n < 2 {
			writeJSON(t, w, http.StatusOK, map[string]any{"uid": "op-async", "status": "Running"})
			return
		}
		writeJSON(t, w, http.StatusOK, map[string]any{"uid": "op-async", "status": "Succeeded"})
	})
	c := newClient(t, mux)
	op, err := c.RunOperation(context.Background(), "op-async")
	if err != nil || op.Status != "Succeeded" {
		t.Fatalf("op=%+v err=%v", op, err)
	}
	if got := atomic.LoadInt32(&polls); got < 2 {
		t.Fatalf("polls=%d, want at least 2", got)
	}
}

func TestRunOperationAsyncFailureReturnsError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/operations/op-fail/run", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusAccepted, map[string]any{"uid": "op-fail", "status": "Accepted"})
	})
	mux.HandleFunc("/api/v1/operations/op-fail", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, map[string]any{"uid": "op-fail", "status": "Failed", "error": "runtime boom"})
	})
	c := newClient(t, mux)
	op, err := c.RunOperation(context.Background(), "op-fail")
	if err == nil || !strings.Contains(err.Error(), "runtime boom") {
		t.Fatalf("op=%+v err=%v", op, err)
	}
}

func TestRunOperationSynchronous200Compatibility(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/operations/op-sync/run", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, map[string]any{"uid": "op-sync", "status": "Succeeded"})
	})
	mux.HandleFunc("/api/v1/operations/op-sync-fail/run", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, map[string]any{"uid": "op-sync-fail", "status": "Failed", "error": "sync failure"})
	})
	c := newClient(t, mux)
	op, err := c.RunOperation(context.Background(), "op-sync")
	if err != nil || op.Status != "Succeeded" {
		t.Fatalf("op=%+v err=%v", op, err)
	}
	if err := runResourceOperation(context.Background(), c, Operation{UID: "op-sync-fail"}); err == nil || !strings.Contains(err.Error(), "sync failure") {
		t.Fatalf("sync failed operation err=%v", err)
	}
}

func TestRunOperationAsyncPollingTimeout(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/operations/op-slow/run", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusAccepted, map[string]any{"uid": "op-slow", "status": "Pending"})
	})
	mux.HandleFunc("/api/v1/operations/op-slow", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, map[string]any{"uid": "op-slow", "status": "Running"})
	})
	c := newClient(t, mux)
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.RunOperation(ctx, "op-slow")
	if err == nil {
		t.Fatal("polling an operation without terminal status must time out")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("polling timeout too long: %s", elapsed)
	}
}
