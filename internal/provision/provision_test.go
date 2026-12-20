package provision

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/synqronlabs/corbie-go/v2/admin"
	"github.com/synqronlabs/corbie-go/v2/admin/api"
	"github.com/synqronlabs/perch/internal/config"
)

func TestEnsureStorageUpdatesExistingIntegration(t *testing.T) {
	for _, active := range []bool{false, true} {
		name := "inactive"
		if active {
			name = "active"
		}
		t.Run(name, func(t *testing.T) {
			integrationID := uuid.New()
			tenantID := uuid.New()
			ref := "perch-test"
			var updates []api.UpdateStorageIntegrationRequest
			var activations []api.SetIntegrationActiveRequest

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				integration := api.StorageIntegration{
					ID: integrationID, TenantID: tenantID, StorageRef: ref,
					DisplayName: "perch archive", IsActive: active, CredentialsPresent: true,
				}
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/v1/tenants/libkush/storage-integrations/ref/"+ref:
					_ = json.NewEncoder(w).Encode(&integration)
				case r.Method == http.MethodPut && r.URL.Path == "/v1/tenants/libkush/storage-integrations/"+integrationID.String():
					var req api.UpdateStorageIntegrationRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Errorf("decode update request: %v", err)
					}
					updates = append(updates, req)
					_ = json.NewEncoder(w).Encode(&integration)
				case r.Method == http.MethodPut && r.URL.Path == "/v1/tenants/libkush/storage-integrations/"+integrationID.String()+"/active":
					var req api.SetIntegrationActiveRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Errorf("decode active request: %v", err)
					}
					activations = append(activations, req)
					integration.IsActive = req.IsActive
					_ = json.NewEncoder(w).Encode(&integration)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			client, err := admin.New(admin.WithBaseURL(server.URL), admin.WithToken("test-token"))
			if err != nil {
				t.Fatal(err)
			}
			cfg := config.S3Config{
				Endpoint: "https://s3.example.test", Region: "eu-central-1", Bucket: "test-bucket",
				AccessKey: "AKIATEST", SecretKey: "test-secret", ForcePathStyle: true,
			}
			if err := ensureStorage(context.Background(), client.Workspace("libkush"), ref, cfg); err != nil {
				t.Fatal(err)
			}
			if len(updates) != 1 {
				t.Fatalf("update calls = %d, want 1", len(updates))
			}
			got := updates[0]
			if got.DisplayName != "perch archive" || got.AccessKey != cfg.AccessKey || got.SecretKey != cfg.Secret() ||
				got.BucketName != cfg.Bucket || got.Region != cfg.Region || got.EndpointURL != cfg.Endpoint ||
				got.ForcePathStyle != cfg.ForcePathStyle {
				t.Fatalf("update request = %+v", got)
			}
			wantActivations := 0
			if !active {
				wantActivations = 1
			}
			if len(activations) != wantActivations {
				t.Fatalf("activation calls = %d, want %d", len(activations), wantActivations)
			}
			for _, req := range activations {
				if !req.IsActive {
					t.Fatal("activation request did not set active")
				}
			}
		})
	}
}
