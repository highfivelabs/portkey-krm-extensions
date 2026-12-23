// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package extensions

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"

	"github.com/highfivelabs/krm-rest-runtime/descriptor"
	"github.com/highfivelabs/krm-rest-runtime/reconciler"
	"github.com/highfivelabs/krm-rest-runtime/rest"
)

// Hooks are for the kinds whose fields Portkey answers in another shape than
// it takes them: each puts the answer in the spec's shape, so that drift is
// compared like with like.
var Hooks = map[string][]reconciler.Hook{
	"AccessPolicy":             {accessPolicy},
	"GatewayDeployment":        {gatewayDeployment},
	"GuardrailMcpServers":      {guardrailServers},
	"Label":                    {label},
	"McpServer":                {mcpServer},
	"McpServerCapabilities":    {pagedEntries("capabilities", "name", "type")},
	"McpServerUserAccess":      {pagedEntries("user_access", "user_id")},
	"OrganisationAuthSettings": {onOffs("is_email_enabled", "is_social_enabled", "is_sso_enabled", "disable_auto_provision_user")},
	"OrganisationEncryption":   {encryptionKey},
	"OrganisationScimSettings": {scimOnce, onOffs("use_only_scim", "use_only_scim_org")},
	"PromptVersionLabel":       {promptVersion},
	"VirtualKey":               {virtualKey},
}

// accessPolicy: a workspace, server or provider may be named by its slug, and
// is answered by its ID.
func accessPolicy(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	exchange{answer: func(_ string, policy map[string]any) error {
		keepSlug(body, policy, "workspace_id")
		keepTargetSlugs(list(body["targets"]), list(policy["targets"]))
		return nil
	}}.with(api)
	return nil
}

// keepTargetSlugs gives the answered targets the slugs the spec names them by.
// They come in any order, so a target named by its slug is taken to be one of
// the same type with the same tools or models that no target of the spec names
// by its ID.
func keepTargetSlugs(want, got []any) {
	taken := make([]bool, len(got))
	pair := func(same func(w, g map[string]any, field string) bool, bySlug bool) {
		for _, x := range want {
			w, _ := x.(map[string]any)
			field := "server_id"
			if w["type"] == "provider" {
				field = "provider_id"
			}
			id, _ := w[field].(string)
			if uuid.MatchString(id) == bySlug {
				continue
			}
			for i, y := range got {
				g, _ := y.(map[string]any)
				if taken[i] || w["type"] != g["type"] || !same(w, g, field) {
					continue
				}
				taken[i] = true
				if bySlug {
					keepSlug(w, g, field)
				}
				for _, names := range []string{"tools", "models"} {
					if sameSet(w[names], g[names]) {
						g[names] = w[names] // in the spec's order
					}
				}
				break
			}
		}
	}
	pair(func(w, g map[string]any, field string) bool {
		if w[field] != g[field] {
			return false
		}
		if models := g["models"]; w["type"] == "provider" && w["models"] == nil && models != nil && models != any("ALL") {
			g[field] = nil // left out, models means all of them: this is not that
		}
		return true
	}, false)
	pair(func(w, g map[string]any, _ string) bool {
		return sameSet(w["tools"], g["tools"]) && sameSet(cmp.Or[any](w["models"], "ALL"), cmp.Or[any](g["models"], "ALL"))
	}, true)
}

// sameSet: a word, or a list in any order.
func sameSet(a, b any) bool {
	al, aList := a.([]any)
	bl, bList := b.([]any)
	if aList && bList {
		return len(al) == len(bl) && !slices.ContainsFunc(al, func(v any) bool { return !slices.Contains(bl, v) })
	}
	return aList == bList && a == b
}

// label: its workspace may be named by its slug.
func label(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	exchange{answer: func(_ string, answered map[string]any) error {
		keepSlug(body, answered, "workspace_id")
		return nil
	}}.with(api)
	return nil
}

// mcpServer: its integration and workspace may be named by their slugs.
func mcpServer(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	exchange{answer: func(_ string, server map[string]any) error {
		keepSlug(body, server, "workspace_id")
		keepSlug(body, server, "mcp_integration_id")
		return nil
	}}.with(api)
	return nil
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// keepSlug gives got the slug want has in field, where got has an ID: which
// slug an ID stands for, the answer does not say.
func keepSlug(want, got map[string]any, field string) {
	w, _ := want[field].(string)
	g, _ := got[field].(string)
	if w != "" && !uuid.MatchString(w) && uuid.MatchString(g) {
		got[field] = w
	}
}

// gatewayDeployment: an update adds to the lists of who may use a deployment,
// and takes what to remove in fields of their own. The workspaces and subs of
// jwt_sub_workspace_mapping are in the answered lists too, and stay there when
// they leave the mapping, unless they are removed. Every read answers
// the token masked, which is not to be written over the one in the Secret.
func gatewayDeployment(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	want, _ := body["auth_settings"].(map[string]any)
	mapping, _ := want["jwt_sub_workspace_mapping"].(map[string]any)
	var mapped = map[string][]any{"workspaces_allowed": nil, "jwt_subs_allowed": nil}
	for sub, workspace := range mapping {
		mapped["jwt_subs_allowed"] = append(mapped["jwt_subs_allowed"], sub)
		mapped["workspaces_allowed"] = append(mapped["workspaces_allowed"], workspace)
	}
	// extra is what now has in field beyond what the spec asks for.
	extra := func(now map[string]any, field string) []any {
		return slices.DeleteFunc(slices.Clone(list(now[field])), func(v any) bool {
			return slices.Contains(list(want[field]), v) || slices.Contains(mapped[field], v)
		})
	}
	_, mapSet := want["jwt_sub_workspace_mapping"]
	// stale is what now has in field only for a mapping the spec dropped.
	stale := func(now map[string]any, field string) []any {
		was, _ := now["jwt_sub_workspace_mapping"].(map[string]any)
		var left []any
		for sub, workspace := range was {
			if mapping[sub] == workspace {
				continue
			}
			left = append(left, map[string]any{"workspaces_allowed": workspace, "jwt_subs_allowed": sub}[field])
		}
		return slices.DeleteFunc(extra(now, field), func(v any) bool { return !slices.Contains(left, v) })
	}
	exchange{
		update: func(body, seen map[string]any) error {
			settings, _ := body["auth_settings"].(map[string]any)
			now, _ := seen["auth_settings"].(map[string]any)
			for field, remove := range map[string]string{"workspaces_allowed": "remove_workspaces_allowed", "jwt_subs_allowed": "remove_subs_allowed"} {
				var gone []any
				if _, set := want[field]; set {
					gone = extra(now, field)
				} else if mapSet {
					gone = stale(now, field)
				}
				if _, set := want[field]; !set && len(gone) > 0 && len(gone) == len(list(now[field])) && len(mapped[field]) == 0 {
					// An empty workspace list lets in every workspace, and what an
					// empty sub list does Portkey does not say: that is for the
					// spec to ask for, not what is left when a mapping goes.
					return fmt.Errorf("taking the last entries out of spec.auth_settings.jwt_sub_workspace_mapping would empty %s, and an empty list may allow all: set spec.auth_settings.%s to what should stay allowed, or to [] to empty it", field, field)
				}
				if len(gone) > 0 {
					settings[remove] = gone
				}
			}
			return nil
		},
		answer: func(method string, deployment map[string]any) error {
			if method != http.MethodPost {
				delete(deployment, "client_auth")
				delete(deployment, "credentials")
			}
			onOff(body, deployment, "is_default")
			now, _ := deployment["auth_settings"].(map[string]any)
			if was, _ := now["jwt_sub_workspace_mapping"].(map[string]any); mapSet {
				for sub := range was {
					if _, wanted := mapping[sub]; !wanted {
						// Drift compares what the spec names: a sub it
						// dropped has to be seen too.
						now["jwt_sub_workspace_mapping"] = nil
					}
				}
			}
			for field := range mapped {
				if _, answered := now[field]; !answered {
					continue
				}
				now[field] = slices.DeleteFunc(list(now[field]), func(v any) bool {
					return slices.Contains(mapped[field], v) && !slices.Contains(list(want[field]), v)
				})
			}
			return nil
		},
	}.with(api)
	return nil
}

// onOff makes each field the spec sets to true or false, and the API answers
// as 1 or 0, true or false.
func onOff(want, got map[string]any, fields ...string) {
	for _, f := range fields {
		if _, set := want[f].(bool); !set {
			continue
		}
		switch fmt.Sprint(got[f]) {
		case "1":
			got[f] = true
		case "0":
			got[f] = false
		}
	}
}

// onOffs are fields set to true or false and answered as 1 or 0.
func onOffs(fields ...string) reconciler.Hook {
	return func(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
		exchange{answer: func(_ string, settings map[string]any) error {
			onOff(body, settings, fields...)
			return nil
		}}.with(api)
		return nil
	}
}

// encryptionKey: the key is set in encryption_settings and answered beside it.
func encryptionKey(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, _ map[string]any) error {
	exchange{answer: func(_ string, settings map[string]any) error {
		if arn, answered := settings["key_arn"]; answered {
			settings["encryption_settings"] = map[string]any{"key_arn": arn, "region": settings["region"]}
		}
		return nil
	}}.with(api)
	return nil
}

// scimOnce: enabling SCIM makes a token, so an update for another setting does
// not enable it again.
func scimOnce(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, _ map[string]any) error {
	exchange{update: func(body, seen map[string]any) error {
		if len(body) > 1 && body["scim_enabled"] == true && seen["scim_enabled"] == true {
			delete(body, "scim_enabled")
		}
		return nil
	}}.with(api)
	return nil
}

// guardrailServers: the servers are set as an object by ID, and read as a
// list of mappings. run_on left out means both stages.
func guardrailServers(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	want, _ := body["mcp_servers"].(map[string]any)
	exchange{answer: func(method string, answer map[string]any) error {
		if method != http.MethodGet {
			clear(answer) // counts of what changed: read the mappings
			return nil
		}
		mappings, listed := answer["list"].([]any)
		if !listed {
			return nil
		}
		servers := map[string]any{}
		for _, m := range mappings {
			mapping, _ := m.(map[string]any)
			id, _ := mapping["mcp_server_id"].(string)
			w, asked := want[id].(map[string]any)
			if !asked {
				// Drift compares what the spec names. A server it does not
				// name has to go, which it would not see.
				answer["mcp_servers"] = nil
				return nil
			}
			_, stages := w["run_on"]
			narrowed := !stages && len(list(mapping["run_on"])) == 1 ||
				len(list(w["mcp_integration_capability_ids"])) == 0 && len(list(mapping["capability_ids"])) > 0
			if narrowed {
				// Left out, they mean both stages and every tool.
				servers[id] = nil
				continue
			}
			servers[id] = map[string]any{
				"run_on":                         inOrderOf(list(w["run_on"]), list(mapping["run_on"])),
				"mcp_integration_capability_ids": inOrderOf(list(w["mcp_integration_capability_ids"]), list(mapping["capability_ids"])),
			}
		}
		answer["mcp_servers"] = servers
		return nil
	}}.with(api)
	return nil
}

// inOrderOf is got, in want's order if they hold the same.
func inOrderOf(want, got []any) []any {
	if len(want) != len(got) || slices.ContainsFunc(want, func(v any) bool { return !slices.Contains(got, v) }) {
		return got
	}
	return want
}

// pagedEntries: field is a list of entries to set, and a read answers every
// entry there is, a page at a time, in data. It is given those the spec
// names, by keys, in the spec's order.
func pagedEntries(field string, keys ...string) reconciler.Hook {
	return func(ctx context.Context, api *rest.Client, k *descriptor.Kind, params map[string]string, body map[string]any) error {
		want := list(body[field])
		exchange{answer: func(method string, answer map[string]any) error {
			if method != http.MethodGet {
				return nil
			}
			found := make([]any, len(want))
			for page, now := 2, answer; ; page++ {
				for _, e := range list(now["data"]) {
					entry, _ := e.(map[string]any)
					for i, w := range want {
						if sameEntry(w, entry, keys) {
							found[i] = entry
						}
					}
				}
				if now["has_more"] != true || !slices.Contains(found, nil) {
					break
				}
				path, err := rest.Expand(k.Read.Path, params)
				if err != nil {
					return err
				}
				query := url.Values{"page": {strconv.Itoa(page)}, "page_size": {"500"}}
				next, err := api.Do(asIs(ctx), http.MethodGet, path+"?"+query.Encode(), nil)
				if err != nil {
					return fmt.Errorf("page %d: %v", page, err) //nolint:errorlint // not %w: a page that is not found is not an object that is gone
				}
				now, _ = next.(map[string]any)
				if len(list(now["data"])) == 0 {
					break
				}
			}
			answer[field] = found
			return nil
		}}.with(api)
		return nil
	}
}

// promptVersion: the label is answered under another name.
func promptVersion(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, _ map[string]any) error {
	exchange{answer: func(_ string, version map[string]any) error {
		if label, answered := version["prompt_version_label_id"]; answered {
			version["label_id"] = label
		}
		return nil
	}}.with(api)
	return nil
}

// virtualKey: the create answers the key's slug inside data, and a secret
// reference may be named by its slug and is answered by its ID.
func virtualKey(_ context.Context, api *rest.Client, _ *descriptor.Kind, _ map[string]string, body map[string]any) error {
	exchange{answer: func(_ string, key map[string]any) error {
		if made, nested := key["data"].(map[string]any); nested {
			maps.Copy(key, made)
			delete(key, "data")
		}
		want, got := list(body["secret_mappings"]), list(key["secret_mappings"])
		for i := range min(len(want), len(got)) {
			w, _ := want[i].(map[string]any)
			g, _ := got[i].(map[string]any)
			if w["target_field"] == g["target_field"] {
				keepSlug(w, g, "secret_reference_id")
			}
		}
		return nil
	}}.with(api)
	return nil
}

func sameEntry(want any, entry map[string]any, keys []string) bool {
	w, _ := want.(map[string]any)
	for _, k := range keys {
		if w[k] == nil || w[k] != entry[k] {
			return false
		}
	}
	return true
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}
