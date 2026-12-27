package client

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"encryption-assistant/internal/container"
)

type fakeWindow struct {
	last       view
	saveAs     string
	folder     string
	unlocks    [][]byte
	creates    [][]byte
	retries    int
	unlocked   int
	files      []string
	zipPrompts int
	wantZip    bool
}

func (f *fakeWindow) pickKey(string) string            { return "" }
func (f *fakeWindow) pickFiles(string) []string        { return f.files }
func (f *fakeWindow) pickFolder(string, string) string { return f.folder }
func (f *fakeWindow) save(string, string, string) string {
	return f.saveAs
}
func (f *fakeWindow) confirmZip() bool {
	f.zipPrompts++
	return f.wantZip
}
func (f *fakeWindow) render(v view) { f.last = v }
func (f *fakeWindow) unlock(_ string, retry bool) ([]byte, error) {
	f.unlocked++
	if retry {
		f.retries++
	}
	if len(f.unlocks) == 0 {
		return nil, context.Canceled
	}
	next := f.unlocks[0]
	f.unlocks = f.unlocks[1:]
	return slices.Clone(next), nil
}
func (f *fakeWindow) create() ([]byte, error) {
	next := f.creates[0]
	f.creates = f.creates[1:]
	return slices.Clone(next), nil
}

func wait(t *testing.T, app *workflow) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for app.busy() {
		if time.Now().After(deadline) {
			t.Fatal("job did not finish")
		}
		app.poll()
		time.Sleep(time.Millisecond)
	}
}

func TestGuidanceAndButtons(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	f := &fakeWindow{}
	app := &workflow{window: f}
	app.refresh()
	if f.last.enabled[buttonEncrypt] || f.last.enabled[buttonClear] || !f.last.enabled[buttonChooseKey] {
		t.Fatalf("unexpected buttons with nothing chosen: %v", f.last.enabled)
	}
	if !strings.Contains(f.last.status, "key") {
		t.Fatalf("first step should be about the key: %q", f.last.status)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	os.WriteFile(file, []byte("x"), 0o600)
	app.key = file
	app.drop([]string{file, file})
	if len(app.items) != 1 || !f.last.enabled[buttonEncrypt] || !f.last.enabled[buttonDecrypt] {
		t.Fatalf("items %v, buttons %v", app.items, f.last.enabled)
	}
	if app.drop([]string{"relative/path"}) {
		t.Fatal("accepted a relative drop")
	}
}

func TestPlanNames(t *testing.T) {
	dir := t.TempDir()
	file, sealed, folder := filepath.Join(dir, "report.pdf"), filepath.Join(dir, "notes.EAF"), filepath.Join(dir, "photos")
	os.WriteFile(file, nil, 0o600)
	os.WriteFile(sealed, nil, 0o600)
	os.Mkdir(folder, 0o700)
	ops, err := plan([]string{file, folder}, false)
	if err != nil || ops[0].target != "report-en.pdf" || ops[1].target != "photos-en.tar" || ops[1].args[0] != "encrypt-dir" {
		t.Fatalf("encrypt plan: %+v, %v", ops, err)
	}
	ops, err = plan([]string{sealed, file}, true)
	if err != nil || ops[0].target != "notes.EAF.decrypted" || ops[1].target != "report.pdf.decrypted" {
		t.Fatalf("decrypt plan: %+v, %v", ops, err)
	}
	if _, err := plan([]string{folder}, true); err == nil {
		t.Fatal("planned to decrypt a folder")
	}
}

// fakeRun stands in for the real operation runner: it asks for the key
// passphrase the way main does and checks it.
func fakeRun(correct string, calls *int) runner {
	return func(ctx context.Context, args []string, progress func(int), prompt func(string) ([]byte, error)) error {
		*calls++
		text := PromptUnlock
		for attempt := 0; attempt < 3; attempt++ {
			value, err := prompt(text)
			if err != nil {
				return err
			}
			if string(value) == correct {
				progress(50)
				return os.WriteFile(args[len(args)-1], []byte("ok"), 0o600)
			}
			text = PromptUnlockRetry
		}
		return container.ErrInvalidKeyFile
	}
}

func TestBatchAsksForPassphraseOnceAndRetries(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, out := t.TempDir(), t.TempDir()
	var items []string
	for _, name := range []string{"one", "two", "three"} {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte(name), 0o600)
		items = append(items, path)
	}
	calls := 0
	f := &fakeWindow{folder: out, unlocks: [][]byte{[]byte("wrong"), []byte("Right-one1")}}
	app := &workflow{window: f, run: fakeRun("Right-one1", &calls), key: filepath.Join(dir, "k"), items: items}
	app.action(buttonEncrypt)
	wait(t, app)
	if calls != 3 || f.unlocked != 2 || f.retries != 1 {
		t.Fatalf("calls %d, unlock dialogs %d, retries %d", calls, f.unlocked, f.retries)
	}
	if f.last.tone != toneSuccess || len(app.items) != 0 || !strings.Contains(f.last.status, "3 items were encrypted") {
		t.Fatalf("status %q (%v), items %v", f.last.status, f.last.tone, app.items)
	}
	for _, name := range []string{"one-en", "two-en", "three-en"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Fatal(err)
		}
	}
	// Running again into the same folder is refused before anything starts.
	app.items = items
	app.action(buttonEncrypt)
	if app.busy() || f.last.tone != toneError || !strings.Contains(f.last.status, "already exists") {
		t.Fatalf("expected refusal, got %q", f.last.status)
	}
}

func TestCancelledUnlockKeepsItems(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	file := filepath.Join(dir, "a")
	os.WriteFile(file, nil, 0o600)
	calls := 0
	f := &fakeWindow{saveAs: filepath.Join(dir, "a.eaf")}
	app := &workflow{window: f, run: fakeRun("x", &calls), key: file, items: []string{file}}
	app.action(buttonEncrypt)
	wait(t, app)
	if len(app.items) != 1 || !strings.HasPrefix(f.last.status, "Cancelled") {
		t.Fatalf("status %q, items %v", f.last.status, app.items)
	}
}

func TestNewPassphraseConfirmationIsReused(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	key := filepath.Join(dir, "new.key")
	f := &fakeWindow{creates: [][]byte{[]byte("Kopi-O kosong")}}
	var got [][]byte
	app := &workflow{window: f, run: func(_ context.Context, args []string, _ func(int), prompt func(string) ([]byte, error)) error {
		for _, text := range []string{PromptNew, PromptRepeat} {
			value, err := prompt(text)
			if err != nil {
				return err
			}
			got = append(got, value)
		}
		return os.WriteFile(args[len(args)-1], nil, 0o600)
	}}
	app.start([]operation{{args: []string{"keygen", "-protect", "-out", key}, target: key}}, key, "")
	wait(t, app)
	if len(got) != 2 || string(got[0]) != "Kopi-O kosong" || string(got[1]) != string(got[0]) {
		t.Fatalf("prompts returned %q", got)
	}
	if app.key != key || rememberedKey() != key || f.last.tone != toneSuccess {
		t.Fatalf("new key not selected and remembered: %q / %q", app.key, rememberedKey())
	}
}

func TestFriendlyErrors(t *testing.T) {
	for err, want := range map[error]string{
		container.ErrInvalidKeyFile: "passphrase is incorrect",
		container.ErrInvalid:        "could not be decrypted",
		os.ErrExist:                 "already exists",
		errors.New("odd failure"):   "Odd failure.",
	} {
		if got := friendly(err); !strings.Contains(got, want) {
			t.Errorf("%v: %q", err, got)
		}
	}
}

func TestPassphraseStatus(t *testing.T) {
	if _, ok := passphraseStatus([]byte("Hello#World"), []byte("Hello#World")); !ok {
		t.Error("valid matching passphrase rejected")
	}
	if _, ok := passphraseStatus([]byte("Hello#World"), []byte("Hello#Worl")); ok {
		t.Error("mismatch accepted")
	}
	rules, _ := passphraseStatus(nil, nil)
	if len(rules) != 5 || rules[4].Met {
		t.Errorf("rules: %+v", rules)
	}
}

func TestDesktopLanguage(t *testing.T) {
	for locale, want := range map[string]string{
		"zh_CN.UTF-8": "zh",
		"zh-Hans":     "zh",
		"en-US":       "en",
		"fr-FR":       "en",
		"":            "en",
	} {
		if got := supportedLanguage(locale); got != want {
			t.Errorf("language for %q = %q, want %q", locale, got, want)
		}
	}
	env := map[string]string{"LC_MESSAGES": "zh_CN.UTF-8", "LANG": "en_US.UTF-8"}
	getenv := func(key string) string { return env[key] }
	if got := linuxLocale(getenv); got != env["LC_MESSAGES"] {
		t.Fatalf("message locale = %q", got)
	}
	env["LC_ALL"] = "C"
	if got := linuxLocale(getenv); got != "C" {
		t.Fatalf("LC_ALL should take precedence, got %q", got)
	}
	old := uiLanguage
	t.Cleanup(func() { uiLanguage = old })
	uiLanguage = "zh"
	if got := (&workflow{}).view().status; got != "请先选择或创建密钥。" {
		t.Errorf("localized welcome = %q", got)
	}
	if got := uiFormat("Saved %d encrypted items in %s.", 3, "test.zip"); got != "已将 3 个加密项目保存到 test.zip。" {
		t.Errorf("localized success = %q", got)
	}
	if got := uiText("Untranslated"); got != "Untranslated" {
		t.Errorf("missing message should fall back to English, got %q", got)
	}
}

func TestWithExtension(t *testing.T) {
	for _, c := range []struct{ path, ext, want string }{
		{"", ".docx", ""},
		{`C:\Users\a\test`, ".docx", `C:\Users\a\test.docx`},
		{"/home/a/2", ".docx", "/home/a/2.docx"},
		{"/home/a/test.docx", ".docx", "/home/a/test.docx"},
		{"/home/a/notes.txt", ".docx", "/home/a/notes.txt"},
		{"/home/a/key", ".key", "/home/a/key.key"},
		{"/home/a/file", "", "/home/a/file"},
	} {
		if got := withExtension(c.path, c.ext); got != c.want {
			t.Errorf("withExtension(%q, %q) = %q, want %q", c.path, c.ext, got, c.want)
		}
	}
}

func TestSecondFileSelectionOffersZip(t *testing.T) {
	dir := t.TempDir()
	var items []string
	for _, name := range []string{"report.PDF", "data.csv", ".settings"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		items = append(items, path)
	}
	key, err := container.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, packageZip := range []bool{true, false} {
		out := t.TempDir()
		archive := filepath.Join(out, "encrypted.zip")
		f := &fakeWindow{folder: out, saveAs: archive, wantZip: packageZip, unlocks: [][]byte{[]byte("key")}}
		calls := 0
		runEncrypt := func(_ context.Context, args []string, _ func(int), _ func(string) ([]byte, error)) error {
			calls++
			source, err := os.ReadFile(args[2])
			if err != nil {
				return err
			}
			var encrypted bytes.Buffer
			if err := container.Encrypt(&encrypted, bytes.NewReader(source), int64(len(source)), key); err != nil {
				return err
			}
			return os.WriteFile(args[len(args)-1], encrypted.Bytes(), 0600)
		}
		app := &workflow{window: f, key: "key", run: runEncrypt}
		f.files = items[:1]
		app.action(buttonAddFiles)
		f.files = nil
		app.action(buttonAddFiles)
		if f.zipPrompts != 0 {
			t.Fatal("ZIP offered before the second successful file selection")
		}
		f.files = items[1:]
		app.action(buttonAddFiles)
		if f.zipPrompts != 1 || app.packageZip != packageZip {
			t.Fatalf("ZIP prompts = %d, package = %t", f.zipPrompts, app.packageZip)
		}
		app.action(buttonEncrypt)
		wait(t, app)
		if f.last.tone != toneSuccess || calls != len(items) || app.fileSelections != 0 || app.packageZip {
			t.Fatalf("status %q, calls %d, remaining selections %d", f.last.status, calls, app.fileSelections)
		}
		expected := []string{"report-en.PDF", "data-en.csv", ".settings-en"}
		if !packageZip {
			for _, name := range expected {
				if _, err := os.Stat(filepath.Join(out, name)); err != nil {
					t.Fatal(err)
				}
			}
			continue
		}
		reader, err := zip.OpenReader(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		if len(reader.File) != len(expected) {
			t.Fatalf("ZIP entry count = %d", len(reader.File))
		}
		for i, entry := range reader.File {
			file, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			var restored bytes.Buffer
			err = container.Decrypt(&restored, file, key)
			file.Close()
			if err != nil || entry.Name != expected[i] || restored.String() != filepath.Base(items[i]) {
				t.Fatalf("unexpected ZIP entry %q: %q (%v)", entry.Name, restored.String(), err)
			}
		}
	}
}
