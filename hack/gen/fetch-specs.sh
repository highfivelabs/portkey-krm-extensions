#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
# Download the vendor's OpenAPI spec at the commit vendor.yaml pins.
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p specs
[ -s specs/portkey.yaml ] || curl -fsSL -o specs/portkey.yaml "https://raw.githubusercontent.com/Portkey-AI/openapi/1ae9c36ce2eff054d4911857cc923bf25ae458c2/openapi.yaml"
