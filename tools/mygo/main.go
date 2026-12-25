// Command mygo prepares the platform-independent part of the native build.
// All edits are restricted to a disposable copy, never the module cache.
package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/format"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed indexed_list.go.txt
var indexedList string

//go:embed wallpaper.go.txt
var wallpaper []byte

const module = "github.com/egoist/mygo"

func main() {
	log.SetFlags(0)
	if len(os.Args) < 5 {
		log.Fatal("usage: mygo source destination goos goarch [goarch ...]")
	}
	src, dst := os.Args[1], os.Args[2]
	if err := os.MkdirAll(dst, 0755); err != nil {
		log.Fatal(err)
	}
	in, err := os.Stat(src)
	if err != nil || !in.IsDir() {
		log.Fatal("missing MyGo source")
	}
	out, err := os.Stat(dst)
	if err != nil || os.SameFile(in, out) {
		log.Fatal("need a separate MyGo destination")
	}
	files := map[string]bool{"go.mod": true, "go.sum": true, "LICENSE": true}
	for _, arch := range os.Args[4:] {
		sources(files, src, os.Args[3], arch)
	}
	for name := range files {
		data, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			log.Fatal(err)
		}
		save(dst, name, data)
	}
	patch(dst, "audio/flac/flac.go", "7868455471E089468E6FE4E87710DDEA00600F3F101137527A448C383F267E1E", "",
		edit{1, "pend  []float32", "block []float32 // reusable decoder buffer\n\tpend  []float32"},
		edit{1, "d.pend = stereo(d.pend[:0], f, int(drop))",
			"if n := 2 * int(f.BlockSize); cap(d.block) < n {\n d.block = make([]float32, 0, n)\n}\nd.pend = stereo(d.block[:0], f, int(drop))"})
	patch(dst, "ui/list.go", "BEDDFDC6F6CE5E9880A48A066E3E6E38952319B8D5733701F0A5713CAD881F78", indexedList,
		edit{3, "fn(l.items[i])", "fn(l.v.at(i))"})
	patch(dst, "ui/virtual.go", "47663E688D9D4BEDCFF3873BAB970AC2C89110F0BBF951F0C706FD85A4A6F247", "",
		lookup("type choice[K comparable] struct {"),
		lookup("type virtual[T any, K comparable] struct {"),
		edit{1, "return findKey(v.n,", "if all && v.lookup != nil {\n index := v.lookup(k)\n return index, index >= 0\n}\nreturn findKey(v.n,"},
		edit{1, "return ch.at, false\n\t}", `return ch.at, false
	}
	if ch.lookup != nil {
		i := ch.lookup(k)
		ch.ok = i >= 0 && i < n
		if ch.ok {
			ch.at, ch.atKey = i, k
		}
		ch.miss = !ch.ok && ch.gen != nil
		if ch.miss {
			ch.missed, ch.missGen = k, ch.gen()
		}
		return ch.at, ch.ok
	}`})
	save(dst, "ui/meiko_wallpaper.go", wallpaper)
}

// Collect the union of architecture-specific assembly, headers and embedded
// assets. Leave tests, examples and the upstream build tools in the cache.
func sources(files map[string]bool, src, system, arch string) {
	const fields = "Dir,Module,GoFiles,CgoFiles,CFiles,CXXFiles,MFiles,HFiles,SFiles,SysoFiles,EmbedFiles"
	cmd := exec.Command("go", "list", "-tags", "sqlite_fts5", "-deps", "-json="+fields, ".")
	cmd.Env = append(os.Environ(), "GOOS="+system, "GOARCH="+arch, "CGO_ENABLED=1")
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	for d.More() {
		var p struct {
			Dir                                           string
			Module                                        *struct{ Path string }
			GoFiles, CgoFiles, CFiles, CXXFiles           []string
			MFiles, HFiles, SFiles, SysoFiles, EmbedFiles []string
		}
		if err := d.Decode(&p); err != nil {
			log.Fatal(err)
		}
		if p.Module == nil || p.Module.Path != module {
			continue
		}
		for _, group := range [][]string{p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.SFiles, p.SysoFiles, p.EmbedFiles} {
			for _, name := range group {
				rel, err := filepath.Rel(src, filepath.Join(p.Dir, name))
				if err != nil || !filepath.IsLocal(rel) {
					log.Fatalf("unexpected MyGo file %s/%s", p.Dir, name)
				}
				files[rel] = true
			}
		}
	}
}

type edit struct {
	n        int
	old, new string
}

func lookup(decl string) edit { return edit{1, decl, decl + "\n\tlookup func(K) int"} }

func patch(dst, name, hash, extra string, edits ...edit) {
	data, err := os.ReadFile(filepath.Join(dst, name))
	if err != nil {
		log.Fatal(err)
	}
	if fmt.Sprintf("%X", sha256.Sum256(data)) != hash {
		log.Fatalf("MyGo %s changed, review the native edits", name)
	}
	code := strings.ReplaceAll(string(data), "\r\n", "\n")
	for _, e := range edits {
		if n := strings.Count(code, e.old); e.old == "" || e.n < 1 || n != e.n {
			log.Fatalf("%s: expected %d matches for %q, found %d", name, e.n, e.old, n)
		}
		code = strings.ReplaceAll(code, e.old, e.new)
	}
	data, err = format.Source([]byte(code + "\n" + extra))
	if err != nil {
		log.Fatal(name, ": ", err)
	}
	save(dst, name, data)
}

func save(dir, name string, data []byte) {
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		log.Fatal(err)
	}
}
