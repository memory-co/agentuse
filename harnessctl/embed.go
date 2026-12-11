// Package harnessctl embeds Server distribution archives and adapter fixtures.
// The packages themselves have no dependency on this Go module.
package harnessctl

import "embed"

// Files exposes the unarchived adapters to execution test fixtures.
//
//go:embed harness/*/harnessctl harness/*/manifest.json harness/*/event.schema.json harness/*/EVENT.md harness/*/README.md harness/*/LICENSE harness/*/lib/*.py
var Files embed.FS

// Bundles is the distribution catalog embedded by agentuse-server.
// Regenerate it with python3 harnessctl/package.py --zip --output-dir harnessctl/bundles.
//
//go:embed bundles/*.zip
var Bundles embed.FS
