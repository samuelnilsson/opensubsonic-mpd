package mpd

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"opensubsonic-mpd/client"
)

func TestHandleCommand_status(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act & Assert
	resp := srv.handleCommand("status")
	if !containsLine(resp, "state: stop") {
		t.Errorf("expected status to contain 'state: stop', got: %v", resp)
	}
	if !containsLine(resp, "OK") {
		t.Errorf("expected status to end with 'OK', got: %v", resp)
	}
}

func TestHandleCommand_stats(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act & Assert
	resp := srv.handleCommand("stats")
	if !containsLine(resp, "OK") {
		t.Errorf("expected stats to end with 'OK', got: %v", resp)
	}
}

func TestHandleCommand_unknown(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act
	resp := srv.handleCommand("foobar")

	// Assert
	if len(resp) != 1 || !strings.Contains(resp[0], "ACK") {
		t.Errorf("expected ACK for unknown command, got: %v", resp)
	}
}

func TestHandleCommand_password(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act & Assert
	resp := srv.handleCommand("password testpass")
	if !containsLine(resp, "OK") {
		t.Errorf("expected OK for password, got: %v", resp)
	}
}

func TestHandleCommand_close(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act & Assert
	resp := srv.handleCommand("close")
	if !containsLine(resp, "OK") {
		t.Errorf("expected OK for close, got: %v", resp)
	}
}

func TestHandleCommand_noidle(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act & Assert
	resp := srv.handleCommand("noidle")
	if !containsLine(resp, "OK") {
		t.Errorf("expected OK for noidle, got: %v", resp)
	}
}

func TestLsinfo(t *testing.T) {
	// Arrange - mock the OpenSubsonic server
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"subsonic-response": {
				"status": "ok",
				"indexes": {
					"index": [
						{"name": "A", "artist": [
							{"id": "1", "name": "Artist A"},
							{"id": "2", "name": "Artist Alpha"}
						]},
						{"name": "B", "artist": [
							{"id": "3", "name": "Artist B"}
						]}
					]
				}
			}
		}`))
	}))
	defer mockSrv.Close()

	creds := Credentials{
		Username: "testuser",
		Password: "testpass",
		Server:   client.New(mockSrv.URL),
	}
	srv := NewServer(":0", creds)
	srv.SetIndexes([]client.Index{
		{Name: "A", Artist: []client.Artist{{ID: "1", Name: "Artist A"}, {ID: "2", Name: "Artist Alpha"}}},
		{Name: "B", Artist: []client.Artist{{ID: "3", Name: "Artist B"}}},
	})

	// Act
	resp := srv.handleCommand("lsinfo")

	// Assert
	if !containsLine(resp, "OK") {
		t.Errorf("expected lsinfo to end with 'OK', got: %v", resp)
	}
	if !containsLine(resp, "directory: Artist A") {
		t.Errorf("expected 'directory: Artist A' in response, got: %v", resp)
	}
	if !containsLine(resp, "directory: Artist Alpha") {
		t.Errorf("expected 'directory: Artist Alpha' in response, got: %v", resp)
	}
	if !containsLine(resp, "directory: Artist B") {
		t.Errorf("expected 'directory: Artist B' in response, got: %v", resp)
	}
}

func TestLsinfo_lsAlias(t *testing.T) {
	creds := Credentials{
		Username: "testuser",
		Password: "testpass",
		Server:   client.New("http://example.com"),
	}
	srv := NewServer(":0", creds)
	srv.SetIndexes([]client.Index{
		{Name: "A", Artist: []client.Artist{{ID: "1", Name: "Test Artist"}}},
	})

	// Act — use "ls" alias
	resp := srv.handleCommand("ls")

	// Assert
	if !containsLine(resp, "OK") {
		t.Errorf("expected ls to end with 'OK', got: %v", resp)
	}
	if !containsLine(resp, "directory: Test Artist") {
		t.Errorf("expected 'directory: Test Artist' in response, got: %v", resp)
	}
}

func TestLsinfo_noArtists(t *testing.T) {
	// Arrange - mock the OpenSubsonic server with empty indexes
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"subsonic-response": {
				"status": "ok",
				"indexes": {
					"index": []
				}
			}
		}`))
	}))
	defer mockSrv.Close()

	creds := Credentials{
		Username: "testuser",
		Password: "testpass",
		Server:   client.New(mockSrv.URL),
	}
	srv := NewServer(":0", creds)

	// Act
	resp := srv.handleCommand("lsinfo")

	// Assert - should have OK but no directories
	if !containsLine(resp, "OK") {
		t.Errorf("expected lsinfo to end with 'OK', got: %v", resp)
	}
	for _, line := range resp {
		if strings.HasPrefix(line, "directory:") {
			t.Errorf("expected no directories in empty result, got: %v", resp)
		}
	}
}
func TestIntegration_mpcLs_real(t *testing.T) {
	// Black-box integration test: build the opensubsonic-mpd binary,
	// start it with a mock OpenSubsonic server, run real `mpc ls`,
	// and assert on output.
	// Tests the full wire: CLI → MPD protocol → artist listing.
	// Requires `mpc` to be available on PATH (install via Nix flake or system package).

	// Skip if mpc is not available
	_, err := exec.LookPath("mpc")
	if err != nil {
		t.Skip("mpc not found in PATH, skipping integration test")
	}

	// Arrange: mock OpenSubsonic server (handles getUser + getIndexes)
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		t.Logf("Mock server received: %s %s", r.Method, r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "getUser.view"):
			_, _ = w.Write([]byte(`{
				"subsonic-response": {
					"status": "ok",
					"version": "1.16.1",
					"type": "opensubsonic",
					"serverVersion": "1.0.0",
					"openSubsonic": true,
					"user": {
						"username": "testuser",
						"email": "test@example.com",
						"adminRole": true,
						"streamRole": true
					}
				}
			}`))
		case strings.HasSuffix(r.URL.Path, "getIndexes.view"):
			_, _ = w.Write([]byte(`{
				"subsonic-response": {
					"status": "ok",
					"version": "1.16.1",
					"indexes": {
						"lastModified": 1234567890,
						"ignoredArticles": "The,A",
						"index": [
							{
								"name": "A",
								"artist": [
									{"id": "1", "name": "Adele"},
									{"id": "2", "name": "Artist Alpha"}
								]
							},
							{
								"name": "T",
								"artist": [
									{"id": "3", "name": "The Beatles"}
								]
							}
						]
					}
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSrv.Close()

	// Build the binary
	binary, err := os.CreateTemp("", "opensubsonic-mpd-*.bin")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	binaryPath := binary.Name()
	binary.Close()
	defer os.Remove(binaryPath)

	buildCmd := exec.Command("go", "build", "-o", binaryPath, "./cmd/opensubsonic-mpd/")
	buildCmd.Dir = ".."
	buildOutput, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, string(buildOutput))
	}

	// Ensure binary is executable
	if err := os.Chmod(binaryPath, 0755); err != nil {
		t.Fatalf("failed to chmod binary: %v", err)
	}

	// Start the binary with the mock server
	port := pickRandomPort(t)
	t.Logf("Starting binary on port %s, mock server: %s", port, mockSrv.URL)
	cmd := exec.Command(binaryPath,
		"-server", mockSrv.URL,
		"-user", "testuser",
		"-password", "testpass",
		"-mpdport", port,
	)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("failed to get stdout: %v", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("failed to get stderr: %v", err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start binary: %v", err)
	}
	defer cmd.Process.Kill()

	// Wait for the MPD server to be ready
	ready := make(chan struct{})
	go func() {
		buf := bufio.NewReader(stdout)
		for {
			line, err := buf.ReadString('\n')
			if err != nil {
				t.Logf("Binary stdout: %v", err)
				return
			}
			t.Logf("Binary stdout: %s", strings.TrimSpace(line))
			if strings.Contains(line, "MPD server listening") {
				close(ready)
				return
			}
		}
	}()

	go func() {
		buf := bufio.NewReader(stderr)
		for {
			line, err := buf.ReadString('\n')
			if err != nil {
				return
			}
			t.Logf("Binary stderr: %s", strings.TrimSpace(line))
		}
	}()

	select {
	case <-ready:
		t.Log("MPD server is ready")
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for MPD server to start")
	}

	// Act: run `mpc ls` against the MPD server
	mpcCmd := exec.Command("mpc", "-h", "127.0.0.1", "-p", port, "ls")
	output, err := mpcCmd.CombinedOutput()
	t.Logf("mpc ls output: %q (len=%d)", string(output), len(output))
	t.Logf("mpc error: %v", err)

	// Raw socket test for debugging
	rawConn, rawErr := net.Dial("tcp", "127.0.0.1:"+port)
	if rawErr == nil {
		rawBuf := bufio.NewReader(rawConn)
		greeting, _ := rawBuf.ReadString('\n')
		t.Logf("Raw greeting: %s", strings.TrimSpace(greeting))
		_, _ = rawConn.Write([]byte("lsinfo\n"))
		rawConn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		var rawResp string
		for {
			line, err := rawBuf.ReadString('\n')
			if err != nil {
				break
			}
			rawResp += line
		}
		t.Logf("Raw lsinfo response:\n%s", rawResp)
		rawConn.Close()
	} else {
		t.Logf("Raw socket failed: %v", rawErr)
	}

	// Assert
	if err != nil {
		t.Fatalf("mpc ls failed: %v\noutput: %s", err, string(output))
	}

	outputStr := string(output)
	if !strings.Contains(outputStr, "Adele") {
		t.Errorf("expected 'Adele' in mpc output, got:\n%s", outputStr)
	}
	if !strings.Contains(outputStr, "Artist Alpha") {
		t.Errorf("expected 'Artist Alpha' in mpc output, got:\n%s", outputStr)
	}
	if !strings.Contains(outputStr, "The Beatles") {
		t.Errorf("expected 'The Beatles' in mpc output, got:\n%s", outputStr)
	}
}

// containsLine checks if any line in the response slice matches the given text.

// pipeRW is a simple in-memory net.Conn for testing.
type pipeRW struct {
	mu       sync.Mutex
	writeBuf strings.Builder
	readIdx  int
	readData string
	closed   bool
	local    net.Addr
}

func (p *pipeRW) Read(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.readIdx >= len(p.readData) {
		return 0, io.EOF
	}
	n := copy(b, p.readData[p.readIdx:])
	p.readIdx += n
	return n, nil
}

func (p *pipeRW) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return 0, io.ErrClosedPipe
	}
	p.writeBuf.Write(b)
	return len(b), nil
}

func (p *pipeRW) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	return nil
}

func (p *pipeRW) Written() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.writeBuf.String()
}

func (p *pipeRW) Feed(s string) {
	p.readData += s
}

func (p *pipeRW) LocalAddr() net.Addr              { return p.local }
func (p *pipeRW) RemoteAddr() net.Addr             { return p.local }
func (p *pipeRW) SetDeadline(time.Time) error      { return nil }
func (p *pipeRW) SetReadDeadline(time.Time) error  { return nil }
func (p *pipeRW) SetWriteDeadline(time.Time) error { return nil }

func TestHandleCommandList_basic(t *testing.T) {
	// Test that command_list_begin/end produces OK with no intermediate responses.
	// Arrange
	srv := NewServer(":0", Credentials{})
	p := &pipeRW{}

	// Act
	go func() {
		p.Feed("command_list_begin\nstatus\nlsinfo\ncommand_list_end\n")
		srv.handleConnection(p)
	}()

	// Give the goroutine time to process
	time.Sleep(100 * time.Millisecond)

	// Assert: only OK, no intermediate responses
	written := p.Written()
	if !strings.Contains(written, "OK\n") {
		t.Errorf("expected OK, got: %s", written)
	}
	lines := strings.Split(strings.TrimSpace(written), "\n")
	// Filter out the greeting (OK MPD ...) and any non-OK lines
	var okCount int
	for _, line := range lines {
		if line == "OK" {
			okCount++
		}
	}
	if okCount != 1 {
		t.Errorf("expected exactly 1 OK line, got %d in:\n%s", okCount, written)
	}
}

func TestHandleCommandList_withError(t *testing.T) {
	// Test that command_list with a failing command suppresses the error
	// and still returns OK at command_list_end (per real MPD behavior).
	// Arrange
	srv := NewServer(":0", Credentials{})
	p := &pipeRW{}

	// Act
	go func() {
		p.Feed("command_list_begin\nstatus\nfoobar\ncommand_list_end\n")
		srv.handleConnection(p)
	}()

	// Give the goroutine time to process
	time.Sleep(100 * time.Millisecond)

	// Assert: OK is still returned despite the failing command
	// (error is suppressed inside command list)
	written := p.Written()
	if !strings.Contains(written, "OK\n") {
		t.Errorf("expected OK (error suppressed), got: %s", written)
	}
	lines := strings.Split(strings.TrimSpace(written), "\n")
	var okCount int
	for _, line := range lines {
		if line == "OK" {
			okCount++
		}
	}
	if okCount != 1 {
		t.Errorf("expected exactly 1 OK line (error suppressed), got %d in:\n%s", okCount, written)
	}
}

func TestHandleCommand_kill(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act
	resp := srv.handleCommand("kill")

	// Assert
	if len(resp) != 1 || !strings.Contains(resp[0], "ACK") {
		t.Errorf("expected ACK for kill, got: %v", resp)
	}
}

func TestHandleCommand_sticker(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act
	resp := srv.handleCommand("sticker get track1 foo")

	// Assert
	if len(resp) != 1 || !strings.Contains(resp[0], "ACK") {
		t.Errorf("expected ACK for sticker, got: %v", resp)
	}
}

func TestHandleCommand_ping(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act & Assert
	resp := srv.handleCommand("ping")
	if !containsLine(resp, "OK") {
		t.Errorf("expected OK for ping, got: %v", resp)
	}
}

func TestHandleCommand_update(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act & Assert
	resp := srv.handleCommand("update")
	if !containsLine(resp, "updating_db: 0") {
		t.Errorf("expected 'updating_db: 0', got: %v", resp)
	}
}

func TestHandleCommand_currentsong(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act & Assert
	resp := srv.handleCommand("currentsong")
	if !containsLine(resp, "OK") {
		t.Errorf("expected OK for currentsong, got: %v", resp)
	}
}

func TestServer_SetDebug(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act
	srv.SetDebug(true)

	// Assert - no panic means it worked (debug output goes to stderr, hard to assert)
}

func TestNewServer_defaultPort(t *testing.T) {
	// Arrange & Act
	srv := NewServer("", Credentials{})

	// Assert
	if srv.addr != ":6600" {
		t.Errorf("expected default port ':6600', got: %q", srv.addr)
	}
}

func TestHandleCommand_list(t *testing.T) {
	// Arrange
	creds := Credentials{
		Username: "testuser",
		Password: "testpass",
		Server:   client.New("http://example.com"),
	}
	srv := NewServer(":0", creds)
	srv.SetIndexes([]client.Index{
		{Name: "Z", Artist: []client.Artist{{ID: "1", Name: "Zebra"}}},
	})

	// Act
	resp := srv.handleCommand("list")

	// Assert
	if !containsLine(resp, "OK") {
		t.Errorf("expected OK for list, got: %v", resp)
	}
	if !containsLine(resp, "directory: Zebra") {
		t.Errorf("expected 'directory: Zebra' from list, got: %v", resp)
	}
}

func TestHandleCommand_find(t *testing.T) {
	// Arrange
	srv := NewServer(":0", Credentials{})

	// Act
	resp := srv.handleCommand("find artist:test")

	// Assert - find is a stub, should just return OK
	if len(resp) != 1 || resp[0] != "OK" {
		t.Errorf("expected 'OK' for find, got: %v", resp)
	}
}

func containsLine(lines []string, text string) bool {
	for _, line := range lines {
		if line == text {
			return true
		}
	}
	return false
}

// pickRandomPort finds a random available TCP port and returns it as a string.
func pickRandomPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on random port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return fmt.Sprintf("%d", port)
}
