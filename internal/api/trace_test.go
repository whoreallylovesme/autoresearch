package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/whoreallylovesme/autoresearch/internal/research"
)

func TestAPITraceGraph(t *testing.T) {
	runtime := newRuntime(t, research.DemoFactory())
	server := httptest.NewServer(newAuthenticatedServer(t, runtime))
	defer server.Close()
	response := request(t, http.MethodPost, server.URL+"/api/v1/run/start", nil)
	response.Body.Close()
	waitForState(t, server.URL, research.StateCompleted)

	response = request(t, http.MethodGet, server.URL+"/api/v1/trace/graph", nil)
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		t.Fatalf("trace graph status = %d", response.StatusCode)
	}
	var graph research.TraceGraph
	if err := json.NewDecoder(response.Body).Decode(&graph); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	response.Body.Close()
	if graph.SchemaVersion != 1 || graph.RunID != runtime.Status().ID || graph.EventSequence != uint64(len(runtime.Events())) {
		t.Fatalf("trace graph metadata = %#v", graph)
	}
	if graph.SuccessPath == nil {
		t.Fatal("completed demo run has no operational success path")
	}
	if !sort.StringsAreSorted(graph.SuccessPath.NodeIDs) || !sort.StringsAreSorted(graph.SuccessPath.EdgeIDs) {
		t.Fatalf("success path is not sorted: %#v", graph.SuccessPath)
	}
	for _, id := range graph.SuccessPath.EdgeIDs {
		if strings.HasPrefix(id, "has_activity:") {
			t.Errorf("success path contains activity edge %s", id)
		}
	}
	for _, id := range []string{"research:" + runtime.Status().ID, "task:research-a", "task:research-b", "task:critic-review", "conclusion:" + runtime.Status().ID} {
		found := false
		for _, node := range graph.Nodes {
			if node.ID == id {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("trace graph is missing %s", id)
		}
	}

	response = request(t, http.MethodPost, server.URL+"/api/v1/trace/graph", nil)
	defer response.Body.Close()
	if response.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST trace graph status = %d", response.StatusCode)
	}
}
