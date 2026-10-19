package main

import (
	_ "embed"
	"strings"
)

// versionFile holds the released version; the Release workflow updates it
// together with package.json (RELEASING.md).
//
//go:embed VERSION
var versionFile string

var version = strings.TrimSpace(versionFile)
