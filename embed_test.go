package config

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/alrusov/log"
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

// useEmbedRoot -- корень встроенной ФС соответствует dir (в службе -- рабочий каталог приложения, куда смонтирован launcher)
func useEmbedRoot(t *testing.T, dir string) {
	prev := embedRoot
	embedRoot = func() string { return dir }

	t.Cleanup(func() {
		embedRoot = prev
	})
}

// caretRoot -- временный корень с «двойниками» встроенных файлов на диске (другое содержимое) и главным файлом,
// который подключает include по пути с "^"
func caretRoot(t *testing.T, include string) (root string, mainFile string) {
	root = t.TempDir()
	useEmbedRoot(t, root)

	writeFile(t, root, "testdata/embed/value.toml", `value = "disk"`+"\n")
	writeFile(t, root, "testdata/embed/disk-only.toml", `value = "disk-only"`+"\n")
	writeFile(t, root, "testdata/embed/caret.toml", `name = "caret-disk"`+"\n{#include ^/nested.toml}\n")
	writeFile(t, root, "testdata/embed/nested.toml", `value = "nested-disk"`+"\n")

	mainFile = writeFile(t, root, "main.toml", `name = "main-disk"`+"\n"+include+"\n")
	return
}

func loadEmbedCfg(t *testing.T, fn string) testEmbedCfg {
	t.Helper()

	var cfg testEmbedCfg
	if err := LoadFile(fn, &cfg); err != nil {
		t.Fatal(err)
	}

	return cfg
}

//----------------------------------------------------------------------------------------------------------------------------//

// "^/..." (как в службах: {#include ^/launcher/toml/x.toml}) ищется во встроенной ФС относительно корня, встроенное важнее диска;
// без Embed -- с диска
func TestEmbedCaretHasPriorityOverDisk(t *testing.T) {
	isolateEnv(t)

	_, fn := caretRoot(t, "{#include ^/testdata/embed/value.toml}")

	useEmbed(t, nil)
	if cfg := loadEmbedCfg(t, fn); cfg.Value != "disk" {
		t.Errorf(`without Embed: value %q, expected "disk"`, cfg.Value)
	}

	useEmbed(t, &testEmbedFS)
	if cfg := loadEmbedCfg(t, fn); cfg.Name != "main-disk" || cfg.Value != "embed" {
		t.Errorf(`with Embed: got %+v, expected name "main-disk" and value "embed"`, cfg)
	}
}

// "^/...", которого нет во встроенной ФС, -- с диска
func TestEmbedCaretMissingFallsBackToDisk(t *testing.T) {
	isolateEnv(t)
	useEmbed(t, &testEmbedFS)

	_, fn := caretRoot(t, "{#include ^/testdata/embed/disk-only.toml}")

	if cfg := loadEmbedCfg(t, fn); cfg.Value != "disk-only" {
		t.Errorf(`value %q, expected "disk-only"`, cfg.Value)
	}
}

// Главный файл по абсолютному пути под корнем и вложенный "^" include в нём -- оба из встроенной ФС; без Embed -- оба с диска
func TestEmbedCaretNestedInclude(t *testing.T) {
	isolateEnv(t)

	root, _ := caretRoot(t, "")
	fn := filepath.Join(root, "testdata", "embed", "caret.toml")

	useEmbed(t, nil)
	if cfg := loadEmbedCfg(t, fn); cfg.Name != "caret-disk" || cfg.Value != "nested-disk" {
		t.Errorf(`without Embed: got %+v, expected name "caret-disk" and value "nested-disk"`, cfg)
	}

	useEmbed(t, &testEmbedFS)
	if cfg := loadEmbedCfg(t, fn); cfg.Name != "caret-embed" || cfg.Value != "nested-embed" {
		t.Errorf(`with Embed: got %+v, expected name "caret-embed" and value "nested-embed"`, cfg)
	}
}

// Путь вне корня во встроенной ФС не ищется, даже если хвост совпадает со встроенным файлом
func TestEmbedOutsideRootReadsDisk(t *testing.T) {
	isolateEnv(t)
	useEmbed(t, &testEmbedFS)

	root, fn := caretRoot(t, "{#include ^/testdata/embed/value.toml}")
	useEmbedRoot(t, filepath.Join(root, "other-root"))

	if cfg := loadEmbedCfg(t, fn); cfg.Value != "disk" {
		t.Errorf(`value %q, expected "disk"`, cfg.Value)
	}
}

// Каталог вместо файла -- ошибка, и для необязательного include тоже (раньше тихо подставлялась пустота)
func TestIncludeDirectoryIsError(t *testing.T) {
	for _, withEmbed := range []bool{false, true} {
		for _, inc := range []string{"{#include ^/testdata/embed}", "{##include ^/testdata/embed}"} {
			t.Run(fmt.Sprintf("embed=%v %s", withEmbed, inc), func(t *testing.T) {
				isolateEnv(t)

				_, fn := caretRoot(t, inc)

				if withEmbed {
					useEmbed(t, &testEmbedFS)
				} else {
					useEmbed(t, nil)
				}

				var cfg testEmbedCfg
				if err := LoadFile(fn, &cfg); err == nil {
					t.Errorf("no error for a directory include, got %+v", cfg)
				}
			})
		}
	}
}

//----------------------------------------------------------------------------------------------------------------------------//

// fileHash -- первые 16 символов sha256 файла на диске, как в журнале
func fileHash(t *testing.T, fn string) string {
	data, err := os.ReadFile(fn)
	if err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16]
}

// В журнал (INFO) пишется, откуда взят каждый файл -- встроенный или с диска -- и хеш его исходного содержимого
func TestConfigFileSourceLogged(t *testing.T) {
	isolateEnv(t)

	root, fn := caretRoot(t, "{#include ^/testdata/embed/value.toml}")
	inc := filepath.Join(root, "testdata", "embed", "value.toml")

	embedHash := fileHash(t, filepath.Join("testdata", "embed", "value.toml")) // из него собрана встроенная ФС
	diskHash := fileHash(t, inc)
	mainHash := fileHash(t, fn)

	if embedHash == diskHash {
		t.Fatalf("embedded and disk twins have the same content, the test does not distinguish them")
	}

	for _, withEmbed := range []bool{false, true} {
		t.Run(fmt.Sprintf("embed=%v", withEmbed), func(t *testing.T) {
			if withEmbed {
				useEmbed(t, &testEmbedFS)
			} else {
				useEmbed(t, nil)
			}

			buf := new(bytes.Buffer)
			log.SetConsoleWriter(buf)
			defer log.SetConsoleWriter(os.Stderr)

			loadEmbedCfg(t, fn)

			out := buf.String()

			expected := []string{
				fmt.Sprintf("Config file %s: disk, sha256 %s", fn, mainHash),
				fmt.Sprintf("Config file %s: disk, sha256 %s", inc, diskHash),
			}

			if withEmbed {
				expected[1] = fmt.Sprintf("Config file %s: embedded testdata/embed/value.toml, sha256 %s", inc, embedHash)
			}

			// строка журнала: "[pid] IN <дата> <время> <сообщение>"
			for _, s := range expected {
				re := regexp.MustCompile(`(?m)^\S+ IN \S+ \S+ ` + regexp.QuoteMeta(s) + `$`)
				if !re.MatchString(out) {
					t.Errorf("log has no INFO line %q\nlog:\n%s", s, out)
				}
			}
		})
	}
}

//----------------------------------------------------------------------------------------------------------------------------//
