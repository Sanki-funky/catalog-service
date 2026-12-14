// Package migrations holds catalog-service's database schema changes as SQL
// files. They are embedded in the binary, so `catalog-service migrate` needs
// nothing else to run. README.md explains how to write one.
package migrations

import "embed"

// FS holds every file in this folder. goose only uses the ones named like
// 00001_create_ingredients.sql and ignores the rest, such as this file and
// README.md. (The pattern is * rather than *.sql because go:embed fails when
// a pattern matches no file, which was true before the first migration.)
//
//go:embed *
var FS embed.FS
