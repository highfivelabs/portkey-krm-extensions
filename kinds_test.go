// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package extensions

import (
	"maps"
	"testing"

	"github.com/highfivelabs/krm-rest-runtime/kindtest"
	"github.com/highfivelabs/krm-rest-runtime/reconciler"
)

// Every kind, against the fake API built from types.yaml: create, update,
// drift repair, delete. It proves the descriptors and the controller agree;
// it does not prove Portkey's API behaves as the descriptors say.
func TestEveryKindOnFake(t *testing.T) {
	kindtest.EveryKind(t, Types, Vendor, fakeHooks())
}

// fakeHooks are the hooks the fake API can do without harm. It answers these
// kinds as they were sent, with the fields Portkey answers instead beside
// them, holding examples: hooks_test.go has them in Portkey's shapes.
func fakeHooks() map[string][]reconciler.Hook {
	hooks := maps.Clone(Hooks)
	delete(hooks, "McpServerCapabilities")
	delete(hooks, "OrganisationEncryption")
	delete(hooks, "PromptVersionLabel")
	return hooks
}
