package research_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/api"
	"github.com/whoreallylovesme/autoresearch/internal/config"
	"github.com/whoreallylovesme/autoresearch/internal/operatorauth"
	"github.com/whoreallylovesme/autoresearch/internal/research"
)

func TestTerminalStreamDrainsFinalizeToolEventBeforeEOF(t *testing.T) {
	configuration, err := config.Load("../../configs/autoresearch.yaml")
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := research.New(configuration, research.DemoFactory())
	if err != nil {
		t.Fatal(err)
	}
	dispatchGap := make(chan struct{})
	releaseDispatch := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseDispatch) }) }
	research.SetAfterToolDispatchForTest(runtime, func(name string) {
		if name != "finalize_research" {
			return
		}
		close(dispatchGap)
		<-releaseDispatch
	})
	runDone := make(chan struct{})
	var runErr error
	go func() {
		defer close(runDone)
		runErr = runtime.Run(context.Background())
	}()
	defer func() {
		release()
		<-runDone
	}()
	select {
	case <-dispatchGap:
	case <-runDone:
		t.Fatalf("run ended before the finalize dispatch gap: %v", runErr)
	}
	events := runtime.Events()
	if events[len(events)-1].Type != "research.completed" {
		t.Fatalf("last event at dispatch gap = %q, want research.completed", events[len(events)-1].Type)
	}

	credential, err := operatorauth.Parse("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8")
	if err != nil {
		t.Fatal(err)
	}
	server, err := api.New(runtime, credential)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/events/stream", nil)
	if err := credential.SetBearer(request); err != nil {
		t.Fatal(err)
	}
	writer := &terminalStreamWriter{
		header: make(http.Header),
		onCompleted: func() {
			release()
			<-runDone
		},
	}
	handlerDone := make(chan struct{})
	go func() {
		defer close(handlerDone)
		server.ServeHTTP(writer, request)
	}()
	<-handlerDone
	if runErr != nil {
		t.Fatalf("run failed: %v", runErr)
	}

	events = runtime.Events()
	finalEvent := events[len(events)-1]
	if finalEvent.Type != "agent.tool_called" || !bytes.Contains(finalEvent.Payload, []byte(`"tool":"finalize_research"`)) {
		t.Fatalf("final durable event = %#v, want successful finalize_research tool event", finalEvent)
	}
	body := writer.body.String()
	if !strings.Contains(body, "event: agent.tool_called\n") || !strings.Contains(body, `"tool":"finalize_research"`) {
		t.Fatalf("terminal SSE closed without finalize_research tool event; final durable sequence = %d\n%s", finalEvent.Sequence, body)
	}
	lastSequence := ""
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "id: ") {
			lastSequence = strings.TrimPrefix(line, "id: ")
		}
	}
	if want := strconv.FormatUint(finalEvent.Sequence, 10); lastSequence != want {
		t.Fatalf("last SSE sequence = %s, want latest durable sequence %s", lastSequence, want)
	}
}

type terminalStreamWriter struct {
	header      http.Header
	body        bytes.Buffer
	onCompleted func()
	completed   sync.Once
}

func (w *terminalStreamWriter) Header() http.Header { return w.header }

func (w *terminalStreamWriter) WriteHeader(int) {}

func (w *terminalStreamWriter) Flush() {}

func (w *terminalStreamWriter) Write(payload []byte) (int, error) {
	written, err := w.body.Write(payload)
	if bytes.Contains(payload, []byte("research.completed")) {
		w.completed.Do(w.onCompleted)
	}
	return written, err
}
