// Package ui holds the embedded HTML templates and static assets.
package ui

import "embed"

// Files contains the html/ templates and static/ assets.
//
//go:embed html static
var Files embed.FS
