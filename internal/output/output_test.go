package output

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestOutputNeverOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output")
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, value := range []string{"first", "second"} {
		workers.Go(func() {
			results <- Write(path, func(w io.Writer) error {
				ready <- struct{}{}
				<-start
				_, err := io.WriteString(w, value)
				return err
			})
		})
	}
	<-ready
	<-ready
	close(start)
	workers.Wait()
	first, second := <-results, <-results
	if first == nil {
		first, second = second, first
	}
	if !errors.Is(first, os.ErrExist) || second != nil {
		t.Fatalf("expected one existing-file error and one success: %v, %v", first, second)
	}
	got, err := os.ReadFile(path)
	if err != nil || (string(got) != "first" && string(got) != "second") {
		t.Fatalf("unexpected output %q: %v", got, err)
	}
}

func TestCopyFallbackNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	file, err := os.CreateTemp(dir, "test-source")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString("data"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "output")
	if err := publishCopy(context.Background(), file, path); err != nil {
		t.Fatal(err)
	}
	if err := publishCopy(context.Background(), file, path); !errors.Is(err, os.ErrExist) {
		t.Fatalf("copy replaced existing file: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "data" {
		t.Fatalf("got %q: %v", got, err)
	}
}

func TestFailedWriteCleansStaging(t *testing.T) {
	dir := t.TempDir()
	simulated := errors.New("simulated write failure")
	err := Write(filepath.Join(dir, "output"), func(w io.Writer) error {
		if _, err := io.WriteString(w, "partial"); err != nil {
			return err
		}
		return simulated
	})
	if !errors.Is(err, simulated) {
		t.Fatalf("got %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("leftover files: %v (%v)", entries, err)
	}
}

func TestNativePublishNamedStage(t *testing.T) {
	dir := t.TempDir()
	stage, discard, err := namedStage(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer discard()
	if _, err := stage.WriteString("staged"); err != nil {
		t.Fatal(err)
	}
	if err := stage.Sync(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "published")
	if err := publish(context.Background(), stage, path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "staged" {
		t.Fatalf("got %q: %v", data, err)
	}
}

func TestCancelAfterStaging(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	err := WriteContext(ctx, filepath.Join(dir, "output"), func(w io.Writer) error {
		_, err := io.WriteString(w, "staged")
		cancel()
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("leftover files: %v (%v)", entries, err)
	}
}

func TestSweepOnlyUnlockedStaleStage(t *testing.T) {
	dir := t.TempDir()
	active, stop, err := namedStage(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	abandoned := filepath.Join(dir, ".eaf-stage-271828")
	if err := os.Mkdir(abandoned, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(abandoned, stageMarker), []byte(stageMagic), 0600); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(abandoned, "data")
	if err := os.WriteFile(staged, []byte("abandoned"), 0600); err != nil {
		t.Fatal(err)
	}
	unknown := filepath.Join(dir, ".eaf-stage-314159")
	if err := os.Mkdir(unknown, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unknown, stageMarker), []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * staleAge)
	sweepStale(dir, future)
	if _, err := os.Stat(abandoned); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("abandoned stage remains: %v", err)
	}
	for _, path := range []string{active.Name(), unknown} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("removed protected path %s: %v", path, err)
		}
	}
}
