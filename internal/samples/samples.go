// Package samples incluye programas de ejemplo para probar la aplicación sin archivos propios.
package samples

import (
	"embed"
	"io/fs"
	"sort"
)

//go:embed files/*
var files embed.FS

// File es un ejemplo embebido.
type File struct {
	Name    string `json:"nombre"`
	Content string `json:"contenido"`
}

// All devuelve los ejemplos ordenados por nombre.
func All() []File {
	entries, _ := fs.ReadDir(files, "files")
	out := make([]File, 0, len(entries))
	for _, e := range entries {
		b, err := files.ReadFile("files/" + e.Name())
		if err != nil {
			continue
		}
		out = append(out, File{Name: e.Name(), Content: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
