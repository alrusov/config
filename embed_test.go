package config

import (
	"embed"
	"os"
	"path/filepath"
	"testing"

	"github.com/alrusov/misc"
)

//----------------------------------------------------------------------------------------------------------------------------//

//go:embed testdata/embed
var testEmbedFS embed.FS

type testEmbedCfg struct {
	Name  string `toml:"name"`
	Value string `toml:"value"`
}

// useEmbed -- embedFS глобальный: включить на время теста и обязательно сбросить, чтобы остальные тесты читали с диска
func useEmbed(t *testing.T, fs *embed.FS) {
	prev := embedFS
	Embed(fs)

	t.Cleanup(func() {
		embedFS = prev
	})
}

// writeFile -- файл на диске под dir, с подкаталогами
func writeFile(t *testing.T, dir string, name string, data string) string {
	fn := filepath.Join(dir, filepath.FromSlash(name))

	if err := os.MkdirAll(filepath.Dir(fn), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(fn, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	return fn
}

// mainOnDisk -- главный файл во временном каталоге (абсолютный путь, во встроенной ФС его нет) с include по имени без префикса.
// Имя без префикса -- единственное, что ищется и во встроенной ФС (как есть), и на диске (misc.AbsPathEx: от каталога бинарника),
// поэтому одноимённый файл с другим содержимым кладётся рядом с тестовым бинарником и убирается после теста
func mainOnDisk(t *testing.T, include string, name string, diskValue string) string {
	if diskValue != "" {
		execDir := misc.AppExecPath()
		writeFile(t, execDir, name, `value = "`+diskValue+`"`+"\n")

		t.Cleanup(func() {
			os.RemoveAll(filepath.Join(execDir, "testdata"))
		})
	}

	return writeFile(t, t.TempDir(), "main.toml", `name = "main-disk"`+"\n{"+include+" "+name+"}\n")
}

//----------------------------------------------------------------------------------------------------------------------------//

// Без Embed всё читается с диска, как до появления embed
func TestEmbedNilReadsDisk(t *testing.T) {
	isolateEnv(t)
	useEmbed(t, nil)

	fn := mainOnDisk(t, "#include", "testdata/embed/value.toml", "disk")

	var cfg testEmbedCfg
	if err := LoadFile(fn, &cfg); err != nil {
		t.Fatal(err)
	}

	if cfg.Value != "disk" {
		t.Errorf(`value: got %q, expected "disk"`, cfg.Value)
	}
}

// С Embed встроенная копия важнее одноимённого файла на диске
func TestEmbedHasPriorityOverDisk(t *testing.T) {
	isolateEnv(t)
	useEmbed(t, &testEmbedFS)

	fn := mainOnDisk(t, "#include", "testdata/embed/value.toml", "disk")

	var cfg testEmbedCfg
	if err := LoadFile(fn, &cfg); err != nil {
		t.Fatal(err)
	}

	if cfg.Name != "main-disk" {
		t.Errorf(`name: got %q, expected "main-disk" (main file is not in embed, must be read from disk)`, cfg.Name)
	}

	if cfg.Value != "embed" {
		t.Errorf(`value: got %q, expected "embed"`, cfg.Value)
	}
}

// С Embed файл, которого нет во встроенной ФС, читается с диска
func TestEmbedMissingFallsBackToDisk(t *testing.T) {
	isolateEnv(t)
	useEmbed(t, &testEmbedFS)

	fn := mainOnDisk(t, "#include", "testdata/embed/disk-only.toml", "disk")

	var cfg testEmbedCfg
	if err := LoadFile(fn, &cfg); err != nil {
		t.Fatal(err)
	}

	if cfg.Value != "disk" {
		t.Errorf(`value: got %q, expected "disk"`, cfg.Value)
	}
}

// С Embed необязательный include ({##include}), которого нет ни во встроенной ФС, ни на диске, -- не ошибка
func TestEmbedOptionalIncludeMissing(t *testing.T) {
	isolateEnv(t)
	useEmbed(t, &testEmbedFS)

	fn := mainOnDisk(t, "##include", "testdata/embed/none.toml", "")

	var cfg testEmbedCfg
	if err := LoadFile(fn, &cfg); err != nil {
		t.Fatal(err)
	}

	if cfg.Name != "main-disk" || cfg.Value != "" {
		t.Errorf(`got %+v, expected name "main-disk" and empty value`, cfg)
	}
}

// С Embed обязательный include, которого нет ни во встроенной ФС, ни на диске, -- ошибка
func TestEmbedMandatoryIncludeMissing(t *testing.T) {
	isolateEnv(t)
	useEmbed(t, &testEmbedFS)

	fn := mainOnDisk(t, "#include", "testdata/embed/none.toml", "")

	var cfg testEmbedCfg
	if err := LoadFile(fn, &cfg); err == nil {
		t.Errorf("no error for a missing mandatory include")
	}
}

// С Embed главный файл берётся из встроенной ФС, и вложенный include в нём -- тоже
func TestEmbedMainFileAndNestedInclude(t *testing.T) {
	isolateEnv(t)
	useEmbed(t, &testEmbedFS)

	var cfg testEmbedCfg
	if err := LoadFile("testdata/embed/main.toml", &cfg); err != nil {
		t.Fatal(err)
	}

	if cfg.Name != "main-embed" {
		t.Errorf(`name: got %q, expected "main-embed"`, cfg.Name)
	}

	if cfg.Value != "nested-embed" {
		t.Errorf(`value: got %q, expected "nested-embed"`, cfg.Value)
	}
}

//----------------------------------------------------------------------------------------------------------------------------//
