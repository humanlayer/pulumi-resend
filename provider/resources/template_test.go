package resources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kylemistele/pulumi-resend/provider/client"
	p "github.com/pulumi/pulumi-go-provider"
	"github.com/pulumi/pulumi-go-provider/infer"
)

func TestShouldPublishTemplate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    *bool
		expected bool
	}{
		{name: "nil defaults to true", input: nil, expected: true},
		{name: "explicit true", input: boolPtr(true), expected: true},
		{name: "explicit false", input: boolPtr(false), expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldPublishTemplate(tt.input); got != tt.expected {
				t.Errorf("shouldPublishTemplate(%v) = %v, want %v", tt.input, got, tt.expected)
			}
		})
	}
}

func TestResolveTemplatePublished(t *testing.T) {
	t.Parallel()

	t.Run("published status wins", func(t *testing.T) {
		got := resolveTemplatePublished(nil, "published")
		if got == nil || !*got {
			t.Errorf("resolveTemplatePublished(nil, published) = %v, want true", got)
		}
	})

	t.Run("draft status wins", func(t *testing.T) {
		got := resolveTemplatePublished(boolPtr(true), "draft")
		if got == nil || *got {
			t.Errorf("resolveTemplatePublished(true, draft) = %v, want false", got)
		}
	})

	t.Run("falls back to input when status empty", func(t *testing.T) {
		got := resolveTemplatePublished(boolPtr(false), "")
		if got == nil || *got {
			t.Errorf("resolveTemplatePublished(false, \"\") = %v, want false", got)
		}
	})
}

func TestTemplateStateFromResponsePublished(t *testing.T) {
	t.Parallel()

	inputs := TemplateArgs{Name: "Welcome", Html: "<h1>Hi</h1>"}
	response := templateResponse{
		Id:        "tmpl_abc",
		Name:      "Welcome",
		Html:      "<h1>Hi</h1>",
		Status:    "published",
		CreatedAt: "2024-01-01T00:00:00Z",
	}

	state := templateStateFromResponse(inputs, response)
	if state.Published == nil || !*state.Published {
		t.Errorf("Published = %v, want true (from status)", state.Published)
	}
}

func TestTemplateDiffPublishedToggles(t *testing.T) {
	t.Parallel()

	template := &Template{}
	resp, err := template.Diff(context.Background(), infer.DiffRequest[TemplateArgs, TemplateState]{
		State: TemplateState{
			TemplateArgs: TemplateArgs{Name: "Welcome", Html: "<h1>Hi</h1>", Published: boolPtr(true)},
		},
		Inputs: TemplateArgs{Name: "Welcome", Html: "<h1>Hi</h1>", Published: boolPtr(false)},
	})
	if err != nil {
		t.Fatalf("Diff returned error: %v", err)
	}
	if !resp.HasChanges {
		t.Error("HasChanges = false, want true when published toggles")
	}
	diff, ok := resp.DetailedDiff["published"]
	if !ok {
		t.Fatal("missing diff entry for published")
	}
	if diff.Kind != p.Update {
		t.Errorf("published diff kind = %v, want Update (in-place)", diff.Kind)
	}
}

func TestTemplateDiffPublishedUnsetMatchesPublishedState(t *testing.T) {
	t.Parallel()

	// State resolved to published (from the API), input left unset (defaults to
	// true): this must NOT produce a perpetual diff.
	template := &Template{}
	resp, err := template.Diff(context.Background(), infer.DiffRequest[TemplateArgs, TemplateState]{
		State: TemplateState{
			TemplateArgs: TemplateArgs{Name: "Welcome", Html: "<h1>Hi</h1>", Published: boolPtr(true)},
		},
		Inputs: TemplateArgs{Name: "Welcome", Html: "<h1>Hi</h1>"},
	})
	if err != nil {
		t.Fatalf("Diff returned error: %v", err)
	}
	if _, ok := resp.DetailedDiff["published"]; ok {
		t.Error("unexpected diff entry for published when unset input matches published state")
	}
}

func TestTemplateCreateDryRunCarriesPublished(t *testing.T) {
	t.Parallel()

	template := NewTemplate(func(ctx context.Context) (*client.Client, error) {
		t.Fatal("client should not be called during dry run")
		return nil, nil
	})

	resp, err := template.Create(context.Background(), infer.CreateRequest[TemplateArgs]{
		DryRun: true,
		Inputs: TemplateArgs{Name: "Welcome", Html: "<h1>Hi</h1>", Published: boolPtr(true)},
	})
	if err != nil {
		t.Fatalf("Create dry run returned error: %v", err)
	}
	if resp.Output.Published == nil || !*resp.Output.Published {
		t.Errorf("Published = %v, want true", resp.Output.Published)
	}
}

// templateTestGetter returns a ClientGetter pointed at the given test server.
func templateTestGetter(serverURL string) ClientGetter {
	return func(ctx context.Context) (*client.Client, error) {
		return client.NewClientWithBaseURL("re_test_key", serverURL), nil
	}
}

func TestTemplateCreatePublishesByDefault(t *testing.T) {
	t.Parallel()

	var publishCalled bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/templates":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(templateIDResponse{Id: "tmpl_default"})
		case r.Method == http.MethodPost && r.URL.Path == "/templates/tmpl_default/publish":
			publishCalled = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/templates/tmpl_default":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(templateResponse{
				Id:     "tmpl_default",
				Name:   "Welcome",
				Html:   "<h1>Hi</h1>",
				Status: "published",
			})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	template := NewTemplate(templateTestGetter(server.URL))
	resp, err := template.Create(context.Background(), infer.CreateRequest[TemplateArgs]{
		Inputs: TemplateArgs{Name: "Welcome", Html: "<h1>Hi</h1>"},
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if !publishCalled {
		t.Error("publish POST was not issued for a template with published unset")
	}
	if resp.Output.Published == nil || !*resp.Output.Published {
		t.Errorf("Published = %v, want true after publish", resp.Output.Published)
	}
}

func TestTemplateCreateDoesNotPublishWhenFalse(t *testing.T) {
	t.Parallel()

	var publishCalled bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/templates":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(templateIDResponse{Id: "tmpl_draft"})
		case r.Method == http.MethodPost && r.URL.Path == "/templates/tmpl_draft/publish":
			publishCalled = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/templates/tmpl_draft":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(templateResponse{
				Id:     "tmpl_draft",
				Name:   "Draft",
				Html:   "<h1>Hi</h1>",
				Status: "draft",
			})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	template := NewTemplate(templateTestGetter(server.URL))
	resp, err := template.Create(context.Background(), infer.CreateRequest[TemplateArgs]{
		Inputs: TemplateArgs{Name: "Draft", Html: "<h1>Hi</h1>", Published: boolPtr(false)},
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if publishCalled {
		t.Error("publish POST was issued for published: false")
	}
	if resp.Output.Published == nil || *resp.Output.Published {
		t.Errorf("Published = %v, want false (draft)", resp.Output.Published)
	}
}

func TestTemplateUpdateRepublishes(t *testing.T) {
	t.Parallel()

	var publishCalled bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/templates/tmpl_upd":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/templates/tmpl_upd/publish":
			publishCalled = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/templates/tmpl_upd":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(templateResponse{
				Id:     "tmpl_upd",
				Name:   "Welcome",
				Html:   "<h1>Updated</h1>",
				Status: "published",
			})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	template := NewTemplate(templateTestGetter(server.URL))
	resp, err := template.Update(context.Background(), infer.UpdateRequest[TemplateArgs, TemplateState]{
		ID:     "tmpl_upd",
		Inputs: TemplateArgs{Name: "Welcome", Html: "<h1>Updated</h1>", Published: boolPtr(true)},
		State:  TemplateState{TemplateArgs: TemplateArgs{Name: "Welcome", Html: "<h1>Hi</h1>"}, Id: "tmpl_upd"},
	})
	if err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	if !publishCalled {
		t.Error("publish POST was not issued after update")
	}
	if resp.Output.Published == nil || !*resp.Output.Published {
		t.Errorf("Published = %v, want true after re-publish", resp.Output.Published)
	}
}

func TestTemplateCreateToleratesAlreadyPublished(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/templates":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(templateIDResponse{Id: "tmpl_idem"})
		case r.Method == http.MethodPost && r.URL.Path == "/templates/tmpl_idem/publish":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			json.NewEncoder(w).Encode(map[string]any{
				"name":    "validation_error",
				"message": `Template "tmpl_idem" is already published.`,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/templates/tmpl_idem":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(templateResponse{
				Id:     "tmpl_idem",
				Name:   "Welcome",
				Html:   "<h1>Hi</h1>",
				Status: "published",
			})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	template := NewTemplate(templateTestGetter(server.URL))
	resp, err := template.Create(context.Background(), infer.CreateRequest[TemplateArgs]{
		Inputs: TemplateArgs{Name: "Welcome", Html: "<h1>Hi</h1>"},
	})
	if err != nil {
		t.Fatalf("Create returned error for already-published template: %v", err)
	}
	if resp.Output.Published == nil || !*resp.Output.Published {
		t.Errorf("Published = %v, want true", resp.Output.Published)
	}
}

func TestTemplateAnnotations(t *testing.T) {
	t.Parallel()

	template := &Template{}
	args := &TemplateArgs{}
	state := &TemplateState{}
	variable := &TemplateVariable{}

	// These should not panic.
	template.Annotate(noopAnnotator{})
	args.Annotate(noopAnnotator{})
	state.Annotate(noopAnnotator{})
	variable.Annotate(noopAnnotator{})
}
