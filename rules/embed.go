/*
 * @file embed.go
 * @brief Embeds the default rule packs shipped with the binary, so that a scan works without any rule file on disk.
 * @author Santiago Caicedo
 */

// Package rules holds the rule packs that ship with sink-php. The files are
// data only; the loader in internal/adapters/rules reads and checks them.
package rules

import "embed"

// FS holds the rule packs that ship with the tool, one directory each:
// "php" for the language and its bundled extensions, "laravel" for the
// framework.
//
//go:embed php/*.yaml laravel/*.yaml
var FS embed.FS
