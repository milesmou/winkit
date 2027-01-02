package sysutil

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The real two-process handshake, without prompting for or changing privileges.
func TestTaskExchange(t *testing.T) {
	const env = "WINKIT_TEST_TASK_ID"
	if id := os.Getenv(env); id != "" {
		client, err := ConnectTask(id)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		buf := make([]byte, 131072)
		if _, err = io.ReadFull(client, buf); err != nil {
			t.Fatal(err)
		}
		if _, err = client.Write(buf); err != nil {
			t.Fatal(err)
		}
		return
	}
	id := strconv.Itoa(os.Getpid()) + "-" + rand.Text()
	server, err := taskListener(id)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTaskExchange$")
	cmd.Env = append(os.Environ(), env+"="+id)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	child, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(child)
	if err = acceptTask(server, child); err != nil {
		windows.CloseHandle(server)
		t.Fatal(err)
	}
	pipe, err := taskFile(server, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer pipe.Close()
	want := bytes.Repeat([]byte("w"), 131072)
	if _, err = pipe.Write(want); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err = io.ReadFull(pipe, got); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("pipe: %v", err)
	}
}

func TestInvalidTaskID(t *testing.T) {
	for _, id := range []string{"", "0-" + rand.Text(), "7-bad", "123-../" + rand.Text(), "42-" + rand.Text() + "/"} {
		if _, err := taskID(id); err == nil {
			t.Error("unexpected task", id)
		}
	}
}
