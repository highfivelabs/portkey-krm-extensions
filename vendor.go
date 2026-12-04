// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package extensions

import (
	"net/http"

	"github.com/highfivelabs/krm-rest-runtime/rest"
)

// Vendor is how the manager reaches Portkey's Admin API (the control plane),
// which takes an organization's Admin API key in the x-portkey-api-key header.
var Vendor = &rest.Vendor{
	Name:           "portkey",
	DefaultBaseURL: "https://api.portkey.ai/v1",
	// AllowedHosts: under the "public" endpoint policy (--endpoints), only
	// these.
	AllowedHosts:   []string{"api.portkey.ai"},
	CredentialKeys: []string{"apiKey"},
	Authorize:      func(r *http.Request, c map[string]string) { r.Header.Set("x-portkey-api-key", c["apiKey"]) },
}
