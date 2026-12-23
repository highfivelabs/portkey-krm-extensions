// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package extensions

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/highfivelabs/krm-rest-runtime/descriptor"
	"github.com/highfivelabs/krm-rest-runtime/reconciler"
	"github.com/highfivelabs/krm-rest-runtime/rest"
)

const (
	id1 = "550e8400-e29b-41d4-a716-446655440001"
	id2 = "550e8400-e29b-41d4-a716-446655440002"
)

// Each hook, on answers in the shapes Portkey's spec gives them: the fake API
// of the other tests answers what it was sent, so it proves none of them.
func TestReadsCompareInTheSpecsShape(t *testing.T) {
	for _, c := range []struct{ name, kind, spec, answer, drift string }{
		{"policy by slugs", "AccessPolicy",
			`{"workspace_id":"ws-a","targets":[{"type":"mcp_server","server_id":"github","tools":["x"]}]}`,
			`{"workspace_id":"` + id1 + `","targets":[{"type":"mcp_server","server_id":"` + id2 + `","tools":["x"]}]}`, ""},
		{"policy by another ID", "AccessPolicy", `{"targets":[{"type":"mcp_server","server_id":"` + id1 + `"}]}`,
			`{"targets":[{"type":"mcp_server","server_id":"` + id2 + `"}]}`, "targets[0].server_id"},
		{"policy by slugs in another order", "AccessPolicy",
			`{"targets":[{"type":"mcp_server","server_id":"github","tools":["a","b"]},{"type":"mcp_server","server_id":"jira","tools":"ALL"},{"type":"provider","provider_id":"openai"}]}`,
			`{"targets":[{"type":"provider","provider_id":"` + id1 + `","models":"ALL"},{"type":"mcp_server","server_id":"` + id2 + `","tools":"ALL"},{"type":"mcp_server","server_id":"` + id1 + `","tools":["b","a"]}]}`, ""},
		{"policy by ID with its tools in another order", "AccessPolicy",
			`{"targets":[{"type":"mcp_server","server_id":"` + id1 + `","tools":["a","b"]}]}`,
			`{"targets":[{"type":"mcp_server","server_id":"` + id1 + `","tools":["b","a"]}]}`, ""},
		{"policy on every model", "AccessPolicy", `{"targets":[{"type":"provider","provider_id":"` + id1 + `"}]}`,
			`{"targets":[{"type":"provider","provider_id":"` + id1 + `","models":"ALL"}]}`, ""},
		{"policy narrowed to one model", "AccessPolicy", `{"targets":[{"type":"provider","provider_id":"` + id1 + `"}]}`,
			`{"targets":[{"type":"provider","provider_id":"` + id1 + `","models":["m"]}]}`, "targets"},
		{"policy's tools changed elsewhere", "AccessPolicy", `{"targets":[{"type":"mcp_server","server_id":"github","tools":["a"]}]}`,
			`{"targets":[{"type":"mcp_server","server_id":"` + id1 + `","tools":["b"]}]}`, "targets"},
		{"label by slug", "Label", `{"workspace_id":"ws-a"}`, `{"workspace_id":"` + id1 + `"}`, ""},
		{"server by slugs", "McpServer", `{"workspace_id":"ws-a","mcp_integration_id":"github"}`,
			`{"workspace_id":"` + id1 + `","mcp_integration_id":"` + id2 + `"}`, ""},
		{"server of another workspace", "McpServer", `{"workspace_id":"ws-a"}`, `{"workspace_id":"ws-b"}`, "workspace_id"},

		{"default as 1", "GatewayDeployment", `{"is_default":true}`, `{"is_default":1}`, ""},
		{"default as 0", "GatewayDeployment", `{"is_default":true}`, `{"is_default":0}`, "is_default"},
		{"mapped subs and workspaces", "GatewayDeployment",
			`{"auth_settings":{"workspaces_allowed":["a"],"jwt_subs_allowed":["s"],"jwt_sub_workspace_mapping":{"t":"b"}}}`,
			`{"auth_settings":{"workspaces_allowed":["a","b"],"jwt_subs_allowed":["s","t"],"jwt_sub_workspace_mapping":{"t":"b"}}}`, ""},
		{"mapping the spec dropped", "GatewayDeployment", `{"auth_settings":{"jwt_sub_workspace_mapping":{"s":"a"}}}`,
			`{"auth_settings":{"jwt_sub_workspace_mapping":{"s":"a","t":"b"}}}`, "auth_settings.jwt_sub_workspace_mapping"},
		{"workspace added elsewhere", "GatewayDeployment", `{"auth_settings":{"workspaces_allowed":["a"]}}`,
			`{"auth_settings":{"workspaces_allowed":["a","c"]}}`, "auth_settings.workspaces_allowed"},

		{"guardrail", "GuardrailMcpServers", `{"mcp_servers":{"` + id1 + `":{"run_on":["output","input"]},"` + id2 + `":{"mcp_integration_capability_ids":["c"]}}}`,
			`[{"mcp_server_id":"` + id1 + `","run_on":["input","output"],"capability_ids":[]},{"mcp_server_id":"` + id2 + `","run_on":["input","output"],"capability_ids":["c"]}]`, ""},
		{"guardrail on a server the spec does not name", "GuardrailMcpServers", `{"mcp_servers":{"` + id1 + `":{}}}`,
			`[{"mcp_server_id":"` + id1 + `"},{"mcp_server_id":"` + id2 + `"}]`, "mcp_servers"},
		{"guardrail narrowed to one stage", "GuardrailMcpServers", `{"mcp_servers":{"` + id1 + `":{}}}`,
			`[{"mcp_server_id":"` + id1 + `","run_on":["input"],"capability_ids":[]}]`, "mcp_servers." + id1},
		{"guardrail narrowed to one tool", "GuardrailMcpServers", `{"mcp_servers":{"` + id1 + `":{}}}`,
			`[{"mcp_server_id":"` + id1 + `","run_on":["input","output"],"capability_ids":["c"]}]`, "mcp_servers." + id1},
		{"guardrail taken off", "GuardrailMcpServers", `{"mcp_servers":{"` + id1 + `":{}}}`, `[]`, "mcp_servers." + id1},
		{"guardrail on none", "GuardrailMcpServers", `{"mcp_servers":{}}`, `[]`, ""},

		{"capabilities", "McpServerCapabilities", `{"capabilities":[{"name":"b","type":"tool","enabled":false},{"name":"a","type":"tool","enabled":true}]}`,
			`{"data":[{"name":"a","type":"prompt","enabled":false},{"name":"a","type":"tool","enabled":true},{"name":"b","type":"tool","enabled":false}],"has_more":false}`, ""},
		{"capability turned on elsewhere", "McpServerCapabilities", `{"capabilities":[{"name":"b","type":"tool","enabled":false}]}`,
			`{"data":[{"name":"b","type":"tool","enabled":true}],"has_more":false}`, "capabilities[0].enabled"},
		{"capability that is not there", "McpServerCapabilities", `{"capabilities":[{"name":"b","type":"tool","enabled":false}]}`,
			`{"data":[],"has_more":false}`, "capabilities[0]"},
		{"user on the next page", "McpServerUserAccess", `{"user_access":[{"user_id":"u9","enabled":true}]}`,
			`{"data":[{"user_id":"u1","enabled":false}],"has_more":true}`, ""},

		{"sign-in as 1 and 0", "OrganisationAuthSettings", `{"is_sso_enabled":true,"is_social_enabled":false,"sso_settings":{"type":"oidc","client_secret":"s"}}`,
			`{"is_sso_enabled":1,"is_social_enabled":0,"sso_settings":{"type":"oidc","client_secret":"***"}}`, ""},
		{"sign-in turned on elsewhere", "OrganisationAuthSettings", `{"is_social_enabled":false}`, `{"is_social_enabled":1}`, "is_social_enabled"},
		{"sign-in never set", "OrganisationAuthSettings", `{"is_social_enabled":false}`, `{"is_social_enabled":null}`, "is_social_enabled"},
		{"encryption", "OrganisationEncryption", `{"encryption_settings":{"region":"r","key_arn":"k"}}`, `{"type":"kms_envelope","region":"r","key_arn":"k"}`, ""},
		{"no encryption", "OrganisationEncryption", `{"encryption_settings":{"region":"r","key_arn":"k"}}`, `{"type":null,"region":null,"key_arn":null}`, "encryption_settings"},
		{"SCIM only", "OrganisationScimSettings", `{"scim_enabled":true,"use_only_scim":true}`, `{"scim_enabled":true,"use_only_scim":1}`, ""},

		{"label", "PromptVersionLabel", `{"label_id":"` + id1 + `"}`, `{"prompt_version_label_id":"` + id1 + `"}`, ""},
		{"another label", "PromptVersionLabel", `{"label_id":"` + id1 + `"}`, `{"prompt_version_label_id":"` + id2 + `"}`, "label_id"},
		{"key's secret by slug", "VirtualKey", `{"secret_mappings":[{"target_field":"key","secret_reference_id":"vault"}]}`,
			`{"secret_mappings":[{"target_field":"key","secret_reference_id":"` + id1 + `"}]}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			spec := decode(t, c.spec)
			got, _ := call(t, c.kind, spec, http.MethodGet, c.answer)
			k := kindOf(t, c.kind)
			drift := reconciler.Drift(spec, reconciler.Normalize(k, spec, got), k.IsWriteOnly)
			if c.drift == "encryption_settings" {
				drift, _, _ = strings.Cut(drift, ".") // either of its two fields
			}
			if drift != c.drift && (c.drift != "targets" || !strings.HasPrefix(drift, "targets")) {
				t.Errorf("drift %q, want %q, in %v", drift, c.drift, got)
			}
		})
	}
}

// An update of a deployment only adds to its lists: what the spec dropped has
// to be removed by name, and what a mapping needs must stay.
func TestDeploymentUpdateRemovesWhatTheSpecDropped(t *testing.T) {
	const now = `{"auth_settings":{"workspaces_allowed":["a","b","m"],"jwt_subs_allowed":["s","t"]}}`
	_, sent := call(t, "GatewayDeployment",
		decode(t, `{"auth_settings":{"workspaces_allowed":["a"],"jwt_subs_allowed":[],"jwt_sub_workspace_mapping":{"t":"m"}}}`), http.MethodPut, now)
	want := decode(t, `{"auth_settings":{"workspaces_allowed":["a"],"remove_workspaces_allowed":["b"],"jwt_subs_allowed":[],"remove_subs_allowed":["s"],"jwt_sub_workspace_mapping":{"t":"m"}}}`)
	if !reflect.DeepEqual(sent, want) {
		t.Errorf("sent %v, want %v", sent, want)
	}
	// A mapping's own subs and workspaces go with it, and no others.
	_, sent = call(t, "GatewayDeployment", decode(t, `{"auth_settings":{"jwt_sub_workspace_mapping":{"alice":"a"}}}`), http.MethodPut,
		`{"auth_settings":{"workspaces_allowed":["a","b","x"],"jwt_subs_allowed":["alice","bob","y"],"jwt_sub_workspace_mapping":{"alice":"a","bob":"b"}}}`)
	want = decode(t, `{"auth_settings":{"jwt_sub_workspace_mapping":{"alice":"a"},"remove_workspaces_allowed":["b"],"remove_subs_allowed":["bob"]}}`)
	if !reflect.DeepEqual(sent, want) {
		t.Errorf("sent %v, want %v", sent, want)
	}
	_, sent = call(t, "GatewayDeployment", decode(t, `{"name":"n"}`), http.MethodPut, now)
	if len(sent) != 1 {
		t.Errorf("a deployment whose spec names no list sent %v", sent)
	}
}

// An empty list may allow everyone: revoking the last mapped sub must not come to
// that unless the spec says so.
func TestLastMappingDoesNotOpenTheDeployment(t *testing.T) {
	const now = `{"auth_settings":{"workspaces_allowed":["b"],"jwt_subs_allowed":["bob"],"jwt_sub_workspace_mapping":{"bob":"b"}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("sent a %s", r.Method)
		}
		_, _ = io.WriteString(w, now)
	}))
	defer srv.Close()
	api := rest.New(Vendor, srv.URL, map[string]string{"apiKey": "k"})
	spec := decode(t, `{"auth_settings":{"jwt_sub_workspace_mapping":{}}}`)
	if err := gatewayDeployment(t.Context(), api, nil, nil, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Do(t.Context(), http.MethodGet, "/object", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Do(t.Context(), http.MethodPut, "/object", spec); err == nil || !strings.Contains(err.Error(), "an empty list may allow all") {
		t.Errorf("error %v, want one that says what an empty list does", err)
	}

	// A mapping that is replaced fills the lists again: that is sent.
	for spec, removed := range map[string]string{
		`{"bob":"c"}`:   `"remove_workspaces_allowed":["b"]`,
		`{"carol":"c"}`: `"remove_workspaces_allowed":["b"],"remove_subs_allowed":["bob"]`,
	} {
		_, sent := call(t, "GatewayDeployment", decode(t, `{"auth_settings":{"jwt_sub_workspace_mapping":`+spec+`}}`), http.MethodPut, now)
		if want := decode(t, `{"auth_settings":{"jwt_sub_workspace_mapping":`+spec+`,`+removed+`}}`); !reflect.DeepEqual(sent, want) {
			t.Errorf("sent %v, want %v", sent, want)
		}
	}

	_, sent := call(t, "GatewayDeployment", decode(t, `{"auth_settings":{"workspaces_allowed":[],"jwt_subs_allowed":[],"jwt_sub_workspace_mapping":{}}}`), http.MethodPut, now)
	want := decode(t, `{"auth_settings":{"workspaces_allowed":[],"remove_workspaces_allowed":["b"],"jwt_subs_allowed":[],"remove_subs_allowed":["bob"],"jwt_sub_workspace_mapping":{}}}`)
	if !reflect.DeepEqual(sent, want) {
		t.Errorf("sent %v, want %v", sent, want)
	}
}

// Only the create answers the token as it is.
func TestMaskedTokenIsNotKept(t *testing.T) {
	const answer = `{"id":"d1","client_auth":"abc","credentials":{"username":"u","password":"p"}}`
	for method, kept := range map[string]bool{http.MethodPost: true, http.MethodGet: false, http.MethodPut: false} {
		got, _ := call(t, "GatewayDeployment", decode(t, `{"name":"n"}`), method, answer)
		if (got["client_auth"] != nil) != kept || (got["credentials"] != nil) != kept {
			t.Errorf("%s: %v, want the token kept: %v", method, got, kept)
		}
	}
}

// SCIM is enabled once: enabling it again could make another token.
func TestScimIsEnabledOnce(t *testing.T) {
	for now, want := range map[string]string{
		`{"scim_enabled":true}`:  `{"use_only_scim":true}`,
		`{"scim_enabled":false}`: `{"scim_enabled":true,"use_only_scim":true}`,
	} {
		_, sent := call(t, "OrganisationScimSettings", decode(t, `{"scim_enabled":true,"use_only_scim":true}`), http.MethodPut, now)
		if !reflect.DeepEqual(sent, decode(t, want)) {
			t.Errorf("SCIM is %s: sent %v, want %s", now, sent, want)
		}
	}
	got, _ := call(t, "OrganisationScimSettings", decode(t, `{"scim_enabled":true}`), http.MethodPut, `{"scim_enabled":true,"scim_token":"abc"}`)
	if got["scim_token"] != "abc" {
		t.Errorf("the token is lost: %v", got)
	}
}

func TestVirtualKeyIsFoundByTheSlugItsCreateAnswers(t *testing.T) {
	got, _ := call(t, "VirtualKey", decode(t, `{"name":"n"}`), http.MethodPost, `{"success":true,"data":{"slug":"openai-1a2b"}}`)
	if from := kindOf(t, "VirtualKey").ID.From; got[from] != "openai-1a2b" {
		t.Errorf("no %s in %v", from, got)
	}
}

// A page that is not found is an error, not a server that is gone.
func TestMissingPageIsNotAMissingServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("page") {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"data":[],"has_more":true}`)
	}))
	defer srv.Close()
	api := rest.New(Vendor, srv.URL, map[string]string{"apiKey": "k"})
	spec := decode(t, `{"capabilities":[{"name":"b","type":"tool","enabled":false}]}`)
	if err := Hooks["McpServerCapabilities"][0](t.Context(), api, kindOf(t, "McpServerCapabilities"), map[string]string{"mcpServerId": "s1"}, spec); err != nil {
		t.Fatal(err)
	}
	_, err := api.Do(t.Context(), http.MethodGet, "/object", nil)
	if err == nil || errors.Is(err, rest.ErrNotFound) || !strings.Contains(err.Error(), "page 2") {
		t.Errorf("error %v, want one that names the page", err)
	}
}

// call runs a kind's hooks on spec, as one sync does, then creates, reads, or
// reads and updates, against an API that always answers answer. It returns
// the last answer as the reconciler sees it, and the body the API got.
func call(t *testing.T, kind string, spec map[string]any, method, answer string) (got, sent map[string]any) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if data := must(io.ReadAll(r.Body)); len(data) > 0 {
			sent = decode(t, string(data))
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "2" {
			_, _ = io.WriteString(w, `{"data":[{"user_id":"u9","enabled":true}],"has_more":false}`)
			return
		}
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	api := rest.New(Vendor, srv.URL, map[string]string{"apiKey": "k"})
	k := kindOf(t, kind)
	for _, hook := range Hooks[kind] {
		if err := hook(t.Context(), api, k, map[string]string{"mcpServerId": "s1"}, spec); err != nil {
			t.Fatal(err)
		}
	}
	var resp any
	var err error
	if method != http.MethodPost {
		resp, err = api.Do(t.Context(), http.MethodGet, "/object", nil)
	}
	if err == nil && method != http.MethodGet {
		resp, err = api.Do(t.Context(), method, "/object", spec)
	}
	if err != nil {
		t.Fatal(err)
	}
	got, _ = resp.(map[string]any)
	return got, sent
}

func kindOf(t *testing.T, name string) *descriptor.Kind {
	t.Helper()
	f := must(descriptor.Parse(Types))
	for i := range f.Kinds {
		if f.Kinds[i].Kind == name {
			return &f.Kinds[i]
		}
	}
	t.Fatalf("no kind %s", name)
	return nil
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return m
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
