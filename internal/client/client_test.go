package client

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"encryption-assistant/internal/container"
)

type fakeWindow struct {
	last       view
	saveAs     string
	suggested  string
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
func (f *fakeWindow) save(_, _, name string) string {
	f.suggested = name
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

func TestViewListsEverySelectedItem(t *testing.T) {
	app := &workflow{}
	for i := range maxItems {
		// Same filename in separate directories must remain distinguishable.
		app.items = append(app.items, filepath.Join("Files", strconv.Itoa(i), "report.pdf"))
	}
	v := app.view()
	if len(v.files) != maxItems {
		t.Fatalf("selection rows: %d", len(v.files))
	}
	for i, row := range v.files {
		if row.name != "report.pdf" || row.directory != filepath.Dir(app.items[i]) {
			t.Fatalf("row %d: %+v", i, row)
		}
	}
	app.items = nil
	if v := app.view(); len(v.files) != 0 {
		t.Fatalf("empty selection: %+v", v.files)
	}
}

func TestSelectionMetadataAndRemoval(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "report.txt"), filepath.Join(t.TempDir(), "report.txt")
	modified := time.Date(2025, 6, 8, 14, 30, 0, 0, time.Local)
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	f := &fakeWindow{}
	app := &workflow{window: f, key: filepath.Join(dir, "private.key")}
	app.action(buttonCreateKey)
	if f.suggested != "private.key" {
		t.Fatalf("suggested key name = %q", f.suggested)
	}
	app.add([]string{first, second})
	if f.last.addFilesLabel() != "Add more files…" ||
		f.last.files[0].cells() != ([4]string{"report.txt", "<1 KB", "08 Jun 2025, 14:30:00", dir}) {
		t.Fatalf("unexpected selection: %+v", f.last)
	}
	app.job = &job{}
	app.removeItems(0)
	app.job = nil
	if len(app.items) != 2 {
		t.Fatal("removed an item during an operation")
	}
	app.removeItems(0)
	if len(app.items) != 1 || app.items[0] != second || len(f.last.files) != 1 || !f.last.enabled[buttonEncrypt] {
		t.Fatalf("unexpected remaining selection: %+v", f.last)
	}
	if _, err := os.Stat(first); err != nil {
		t.Fatalf("removed the source file: %v", err)
	}
	app.removeItems(0)
	if f.last.addFilesLabel() != "Add files…" || f.last.enabled[buttonEncrypt] {
		t.Fatalf("unexpected empty selection: %+v", f.last)
	}
}

func TestFileSizeUnits(t *testing.T) {
	for bytes, want := range map[int64]string{
		0: "0 KB", 1: "<1 KB", 1000: "1 KB", 1500: "1.5 KB",
		999_999: "1 MB", 12_400_000: "12.4 MB", 3_250_000_000: "3.2 GB", 2_000_000_000_000: "2 TB",
	} {
		if got := fileSize(bytes); got != want {
			t.Errorf("fileSize(%d) = %q, want %q", bytes, got, want)
		}
	}
}

func TestSelectedFilesBatch(t *testing.T) {
	dir := t.TempDir()
	var items []string
	for _, name := range []string{"first.txt", "second.txt", "third.txt", "fourth.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		items = append(items, path)
	}

	for _, test := range []struct {
		name       string
		button     int
		zip        bool
		fail       bool
		remaining  []string
		zipPrompts int
	}{
		{"encrypt separately", buttonEncrypt, false, false, []string{items[0], items[2]}, 1},
		{"encrypt to ZIP", buttonEncrypt, true, false, []string{items[0], items[2]}, 1},
		{"ZIP rolls back", buttonEncrypt, true, true, items, 1},
		{"decrypt stops partway", buttonDecrypt, false, true, []string{items[0], items[2], items[3]}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			out := t.TempDir()
			f := &fakeWindow{folder: out, wantZip: test.zip, saveAs: filepath.Join(out, "batch.zip")}
			var processed []string
			app := &workflow{window: f, key: filepath.Join(dir, "key"), items: items}
			app.run = func(_ context.Context, args []string, _ func(int), _ func(string) ([]byte, error)) error {
				processed = append(processed, args[2])
				if test.fail && len(processed) == 2 {
					return errors.New("failed")
				}
				if test.button == buttonEncrypt {
					return os.WriteFile(args[len(args)-1], []byte("test"), 0o600)
				}
				return nil
			}
			app.action(test.button, 1, 3)
			wait(t, app)
			if !slices.Equal(processed, []string{items[1], items[3]}) {
				t.Fatalf("processed %v", processed)
			}
			if !slices.Equal(app.items, test.remaining) || f.zipPrompts != test.zipPrompts {
				t.Fatalf("items %v, ZIP prompts %d, status %q", app.items, f.zipPrompts, f.last.status)
			}
		})
	}

	f := &fakeWindow{}
	app := &workflow{window: f, items: items}
	before := app.view().files
	app.removeItems(0, 2)
	if !slices.Equal(app.items, []string{items[1], items[3]}) {
		t.Fatalf("after removal: %v", app.items)
	}
	if retained := retainedSelection(before, f.last.files, []int{1, 2, 3}); !slices.Equal(retained, []int{0, 1}) {
		t.Fatalf("after retaining the selected rows: %v", retained)
	}
}

func isOpaqueName(name string) bool {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	label, suffix, found := strings.Cut(stem, "-")
	return found && slices.Contains([]string{"Memo", "Meeting Notes", "Work Plan", "Project Notes", "Reference Notes"}, label) &&
		len(suffix) == 10 && strings.Trim(suffix, "0123456789") == ""
}

func TestPlanNames(t *testing.T) {
	dir := t.TempDir()
	file, sealed, folder := filepath.Join(dir, "report.pdf"), filepath.Join(dir, "notes.EAF"), filepath.Join(dir, "photos")
	os.WriteFile(file, nil, 0o600)
	os.WriteFile(sealed, nil, 0o600)
	os.Mkdir(folder, 0o700)
	ops, err := plan([]string{file, folder}, false, false)
	if err != nil || !isOpaqueName(ops[0].target) || !isOpaqueName(ops[1].target) || filepath.Ext(ops[0].target) != ".pdf" || filepath.Ext(ops[1].target) != ".enc" || ops[1].args[0] != "encrypt-dir" {
		t.Fatalf("encrypt plan: %+v, %v", ops, err)
	}
	ops, err = plan([]string{sealed, file}, true, false)
	if err != nil || ops[0].target != "" || ops[1].target != "" {
		t.Fatalf("decrypt plan: %+v, %v", ops, err)
	}
	if _, err := plan([]string{folder}, true, false); err == nil {
		t.Fatal("planned to decrypt a folder")
	}
}

func TestKeepOriginalOutputNames(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Meeting Notes.DOCX")
	folder := filepath.Join(dir, "Work Plans")
	if err := os.WriteFile(file, []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(_ context.Context, args []string, _ func(int), _ func(string) ([]byte, error)) error {
		return os.WriteFile(args[len(args)-1], []byte("encrypted"), 0o600)
	}
	out := t.TempDir()
	f := &fakeWindow{folder: out}
	app := &workflow{window: f, key: "private.key", run: run, keepOriginal: true, items: []string{file}}
	app.action(buttonEncrypt)
	wait(t, app)
	data, err := os.ReadFile(filepath.Join(out, filepath.Base(file)))
	if err != nil || string(data) != "encrypted" || f.zipPrompts != 0 {
		t.Fatalf("single copy: %q, %v, %d ZIP prompts", data, err, f.zipPrompts)
	}
	app.items = []string{file}
	f.folder = dir
	app.action(buttonEncrypt)
	if app.busy() || f.last.tone != toneError || len(app.items) != 1 {
		t.Fatalf("output collision: %q", f.last.status)
	}
	data, err = os.ReadFile(file)
	if err != nil || string(data) != "source" {
		t.Fatalf("source after output collision: %q, %v", data, err)
	}

	app.items = []string{file, folder}
	f.wantZip, f.saveAs = true, filepath.Join(out, "batch.zip")
	app.action(buttonEncrypt)
	wait(t, app)
	archive, err := zip.OpenReader(f.saveAs)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var names []string
	for _, entry := range archive.File {
		names = append(names, entry.Name)
	}
	if !slices.Equal(names, []string{"Meeting Notes.DOCX", "Work Plans.enc"}) {
		t.Fatalf("ZIP entries = %v", names)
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
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 3 {
		t.Fatalf("outputs: %v, %v", entries, err)
	}
	for _, entry := range entries {
		if !isOpaqueName(entry.Name()) {
			t.Fatalf("unexpected output %q", entry.Name())
		}
	}
	// The same files can be encrypted again without overwriting prior copies.
	app.items = items
	f.unlocks = [][]byte{[]byte("Right-one1")}
	app.action(buttonEncrypt)
	wait(t, app)
	entries, err = os.ReadDir(out)
	if err != nil || len(entries) != 6 {
		t.Fatalf("expected distinct outputs: %v, %v", entries, err)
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
	app.start([]operation{{args: []string{"keygen", "-out", key}, target: key}}, key, "")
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
	if _, ok := passphraseStatus([]byte("Hello#World-Example"), []byte("Hello#World-Example")); !ok {
		t.Error("valid matching passphrase rejected")
	}
	if _, ok := passphraseStatus([]byte("Hello#World-Example"), []byte("Hello#Worl-Example")); ok {
		t.Error("mismatch accepted")
	}
	rules, _ := passphraseStatus(nil, nil)
	if len(rules) != 5 || rules[4].Met {
		t.Errorf("rules: %+v", rules)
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

func TestEncryptOffersZipForMultipleFiles(t *testing.T) {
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
			if err := container.EncryptPrivateEnvelope(&encrypted, bytes.NewReader(source), int64(len(source)), filepath.Base(args[2]), key); err != nil {
				return err
			}
			return os.WriteFile(args[len(args)-1], encrypted.Bytes(), 0600)
		}
		app := &workflow{window: f, key: "key", run: runEncrypt}
		f.files = items
		app.action(buttonAddFiles)
		if f.zipPrompts != 0 {
			t.Fatal("ZIP offered while selecting files")
		}
		app.action(buttonEncrypt)
		wait(t, app)
		if f.zipPrompts != 1 || f.last.tone != toneSuccess || calls != len(items) || len(app.items) != 0 {
			t.Fatalf("status %q, calls %d, ZIP prompts %d", f.last.status, calls, f.zipPrompts)
		}
		if !packageZip {
			entries, err := os.ReadDir(out)
			if err != nil || len(entries) != len(items) {
				t.Fatalf("unexpected encrypted outputs: %v (%v)", entries, err)
			}
			for _, entry := range entries {
				if !isOpaqueName(entry.Name()) {
					t.Fatalf("non-private output name: %q", entry.Name())
				}
			}
			continue
		}
		reader, err := zip.OpenReader(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		if len(reader.File) != len(items) {
			t.Fatalf("ZIP entry count = %d", len(reader.File))
		}
		for i, entry := range reader.File {
			file, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			var restored bytes.Buffer
			name, err := container.DecryptWithName(&restored, file, key)
			file.Close()
			if err != nil || !isOpaqueName(entry.Name) || filepath.Ext(entry.Name) != []string{".PDF", ".csv", ""}[i] || name != filepath.Base(items[i]) || restored.String() != filepath.Base(items[i]) {
				t.Fatalf("unexpected ZIP entry %q: %q (%v)", entry.Name, restored.String(), err)
			}
		}
	}
}
