package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// Run real Windows processes and the MyGo listener without requesting UAC.
func TestRelaunchHandoff(t *testing.T) {
	if mode := os.Getenv("WINKIT_TEST_INSTANCE"); mode != "" {
		mygo.App.SetName(os.Getenv("WINKIT_TEST_NAME"))
		var args []string
		if mode == "restart" {
			args = []string{"--winkit-restart-from=" + os.Getenv("WINKIT_TEST_PID")}
		}
		fmt.Println("starting")
		primary, relaunched := claimInstance(args)
		fmt.Printf("primary=%t restart=%t\n", primary, relaunched)
		if mode == "hold" {
			_, _ = io.Copy(io.Discard, os.Stdin)
		}
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	t.Setenv("WINKIT_TEST_NAME", fmt.Sprintf("WinKit-test-%d", os.Getpid()))
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	start := func(mode string) (int, io.WriteCloser, <-chan string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRelaunchHandoff$")
		cmd.Env = append(os.Environ(), "WINKIT_TEST_INSTANCE="+mode)
		cmd.Stderr = os.Stderr
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		lines := make(chan string, 4)
		go func() {
			defer close(lines)
			scanner := bufio.NewScanner(out)
			for scanner.Scan() {
				lines <- scanner.Text()
			}
		}()
		t.Cleanup(func() {
			in.Close()
			if err := cmd.Wait(); err != nil {
				t.Errorf("%s: %v", mode, err)
			}
		})
		if got := <-lines; got != "starting" {
			t.Fatalf("%s did not start: %q", mode, got)
		}
		return cmd.Process.Pid, in, lines
	}

	pid, release, old := start("hold")
	if got := <-old; got != "primary=true restart=false" {
		t.Fatal("first launch:", got)
	}
	_, _, normal := start("normal")
	if got := <-normal; got != "primary=false restart=false" {
		t.Fatal("ordinary second launch:", got)
	}
	t.Setenv("WINKIT_TEST_PID", strconv.Itoa(pid))
	_, _, restarted := start("restart")
	select {
	case got := <-restarted:
		t.Fatal("restart returned before the old instance exited:", got)
	case <-time.After(250 * time.Millisecond):
	}
	release.Close()
	if got := <-restarted; got != "primary=true restart=true" {
		t.Fatal("restart after release:", got)
	}
}
