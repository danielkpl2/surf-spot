// Package migrations embeds the versioned SQL schemas for the platform and
// the simulated client. Each process owns a separate database.
package migrations

import (
	"embed"
	"io/fs"
)

//go:embed platform/*.sql client/*.sql
var files embed.FS

// Platform returns the platform database migrations.
func Platform() fs.FS { return sub("platform") }

// Client returns the simulated client database migrations.
func Client() fs.FS { return sub("client") }

func sub(dir string) fs.FS {
	f, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return f
}
