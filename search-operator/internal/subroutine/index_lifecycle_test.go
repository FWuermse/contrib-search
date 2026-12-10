/*
Copyright The Platform Mesh Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package subroutine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pmsearchv1alpha1 "go.platform-mesh.io/search-operator/api/v1alpha1"
	"go.platform-mesh.io/search-operator/internal/opensearch"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestIndexLifecycleUpdatesExistingMapping(t *testing.T) {
	for _, tc := range []struct {
		name, indexName, modelID string
		paused, rejectMapping    bool
		wantUpdates              int
		wantError                string
	}{
		{name: "adds semantic mapping on repeated reconciliation", indexName: "pm-org-components", modelID: "encoder-id", wantUpdates: 2},
		{name: "updates legacy index", indexName: "org", modelID: "encoder-id", wantUpdates: 2},
		{name: "rejects missing model ID", indexName: "pm-org-components", wantError: "semantic model id is required"},
		{name: "propagates incompatible mapping error", indexName: "pm-org-components", modelID: "encoder-id", rejectMapping: true, wantUpdates: 1, wantError: "failed to update index mapping"},
		{name: "paused index makes no requests", indexName: "pm-org-components", paused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			updates, requests := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodHead:
					if r.URL.Path != "/"+tc.indexName {
						w.WriteHeader(http.StatusNotFound)
					}
				case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/"+tc.indexName+"/_settings/"):
					if _, err := fmt.Fprintf(w, `{"%s":{"settings":{"index":{"number_of_shards":"1","number_of_replicas":"0"}}}}`, tc.indexName); err != nil {
						t.Errorf("write test response: %v", err)
					}
				case r.Method == http.MethodPut && r.URL.Path == "/"+tc.indexName+"/_mapping":
					updates++
					var body struct {
						Properties map[string]json.RawMessage `json:"properties"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					var semantic struct {
						Properties map[string]struct {
							Properties map[string]struct {
								Type    string `json:"type"`
								ModelID string `json:"model_id"`
							} `json:"properties"`
						} `json:"properties"`
					}
					if err := json.Unmarshal(body.Properties["semantic_fields"], &semantic); err != nil {
						t.Error(err)
					}
					field := semantic.Properties["spec"].Properties["description"]
					if field.Type != "semantic" || field.ModelID != tc.modelID {
						t.Errorf("unexpected semantic field: %+v", field)
					}
					if tc.rejectMapping {
						w.WriteHeader(http.StatusBadRequest)
						if _, err := fmt.Fprint(w, `{"error":{"type":"illegal_argument_exception","reason":"incompatible mapping"},"status":400}`); err != nil {
							t.Errorf("write test response: %v", err)
						}
						return
					}
					if _, err := fmt.Fprint(w, `{"acknowledged":true}`); err != nil {
						t.Errorf("write test response: %v", err)
					}
				case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/_alias/"):
					if _, err := fmt.Fprint(w, `{"acknowledged":true}`); err != nil {
						t.Errorf("write test response: %v", err)
					}
				default:
					t.Errorf("unexpected request (must not recreate or delete index): %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusInternalServerError)
				}
			}))
			defer server.Close()
			client, err := opensearch.NewClient(opensearch.Config{URL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			s := NewIndexLifecycleSubroutine(nil, client, "pm", tc.modelID)
			si := &pmsearchv1alpha1.SearchIndex{ObjectMeta: metav1.ObjectMeta{Name: "pm-org-components", Labels: map[string]string{searchIndexOrgClusterIDLabel: "org"}, Annotations: map[string]string{searchIndexOrgClusterIDAnnotation: "org"}}, Spec: pmsearchv1alpha1.SearchIndexSpec{OrganizationClusterID: "org", SemanticFields: []string{"spec.description"}, Paused: tc.paused}}
			for range 2 {
				_, opErr := s.Process(t.Context(), si)
				if tc.wantError != "" {
					if opErr == nil || !strings.Contains(opErr.Err().Error(), tc.wantError) {
						t.Fatalf("got %v, want %s", opErr, tc.wantError)
					}
					break
				}
				if opErr != nil {
					t.Fatal(opErr)
				}
			}
			if updates != tc.wantUpdates {
				t.Errorf("mapping updates = %d, want %d", updates, tc.wantUpdates)
			}
			if tc.paused && requests != 0 {
				t.Errorf("paused index made %d requests", requests)
			}
		})
	}
}
