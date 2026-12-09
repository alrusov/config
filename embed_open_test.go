package config

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
)

//----------------------------------------------------------------------------------------------------------------------------//

func TestEmbedOpen(t *testing.T) {
	root := t.TempDir()
	useEmbed(t, &testEmbedFS)
	useEmbedRoot(t, root)

	// файл
	f := EmbedOpen(filepath.Join(root, "testdata", "embed", "value.toml"))
	if f == nil {
		t.Fatal("file: nil")
	}

	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(data), "embed") {
		t.Errorf("file: unexpected content %q", data)
	}

	// каталог
	d := EmbedOpen(filepath.Join(root, "testdata", "embed"))
	if d == nil {
		t.Fatal("dir: nil")
	}

	fi, err := d.Stat()
	d.Close()
	if err != nil {
		t.Fatal(err)
	}

	if !fi.IsDir() {
		t.Error("dir: not a directory")
	}

	// нет во встроенной ФС -- читать с диска
	if f := EmbedOpen(filepath.Join(root, "testdata", "embed", "disk-only.toml")); f != nil {
		f.Close()
		t.Error("missing: not nil")
	}

	// вне корня и относительный путь -- не ищется
	if f := EmbedOpen(filepath.Join(filepath.Dir(root), "testdata", "embed", "value.toml")); f != nil {
		f.Close()
		t.Error("outside root: not nil")
	}

	if f := EmbedOpen("testdata/embed/value.toml"); f != nil {
		f.Close()
		t.Error("relative: not nil")
	}
}

func TestEmbedOpenWithoutEmbed(t *testing.T) {
	root := t.TempDir()
	useEmbed(t, nil)
	useEmbedRoot(t, root)

	if f := EmbedOpen(filepath.Join(root, "testdata", "embed", "value.toml")); f != nil {
		f.Close()
		t.Error("without Embed: not nil")
	}
}
