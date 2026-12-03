package mpd

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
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
	// Same mock as TestLsinfo
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"subsonic-response": {
				"status": "ok",
				"indexes": {
					"index": [
						{"name": "A", "artist": [
							{"id": "1", "name": "Test Artist"}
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

func TestIntegration_mpcLs(t *testing.T) {
	// Full integration: connect with a TCP client and send lsinfo like mpc does.
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"subsonic-response": {
				"status": "ok",
				"indexes": {
					"index": [
						{"name": "A", "artist": [
							{"id": "1", "name": "The Beatles"}
						]}
					]
				}
			}
		}`))
	}))
	defer mockSrv.Close()

	// Start MPD server on a random port
	creds := Credentials{
		Username: "testuser",
		Password: "testpass",
		Server:   client.New(mockSrv.URL),
	}
	mpdSrv := NewServer(":0", creds)

	// Listen on a real port
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	mpdSrv.addr = listener.Addr().String()

	go func() {
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			mpdSrv.handleConnection(conn)
		}
	}()

	// Act: connect as an MPD client
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to connect: %v", err)
	}
	defer conn.Close()

	reader := bufio.NewReader(conn)

	// Read greeting
	greeting, _ := reader.ReadString('\n')
	if !strings.Contains(greeting, "OK MPD") {
		t.Errorf("expected MPD greeting, got: %s", greeting)
	}

	// Send lsinfo command
	_, _ = conn.Write([]byte("lsinfo\n"))

	// Read responses: use a deadline to avoid blocking forever
	// since the server keeps waiting for more commands
	conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	var response string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		response += line
	}

	// Assert
	if !strings.Contains(response, "directory: The Beatles") {
		t.Errorf("expected 'directory: The Beatles' in response, got:\n%s", response)
	}
	if !strings.Contains(response, "OK\n") {
		t.Errorf("expected 'OK' in response, got:\n%s", response)
	}
}

// containsLine checks if any line in the response slice matches the given text.
func TestIntegration_commandList(t *testing.T) {
	// command_list_begin/end: mpc wraps commands in this batch mode.
	// Arrange - mock the OpenSubsonic server
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"subsonic-response": {
				"status": "ok",
				"indexes": {
					"index": [
						{"name": "A", "artist": [{"id": "1", "name": "Artist A"}]}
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
	mpdSrv := NewServer(":0", creds)

	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	mpdSrv.addr = listener.Addr().String()

	go func() {
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			mpdSrv.handleConnection(conn)
		}
	}()

	// Act: connect and send a command list
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to connect: %v", err)
	}
	defer conn.Close()

	reader := bufio.NewReader(conn)

	// Read greeting
	_, _ = reader.ReadString('\n')

	// Send command_list with status + lsinfo
	_, _ = conn.Write([]byte("command_list_begin\n"))
	_, _ = conn.Write([]byte("status\n"))
	_, _ = conn.Write([]byte("lsinfo\n"))
	_, _ = conn.Write([]byte("command_list_end\n"))

	// Read all responses: use a deadline since server blocks forever
	conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	var response string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		response += line
	}

	// Assert
	if !strings.Contains(response, "state: stop") {
		t.Errorf("expected 'state: stop' from status, got:\n%s", response)
	}
	if !strings.Contains(response, "directory: Artist A") {
		t.Errorf("expected 'directory: Artist A' from lsinfo, got:\n%s", response)
	}
}

func TestIntegration_commandListWithFailure(t *testing.T) {
	// command_list with a failing command should return accumulated responses + error.
	// Arrange
	mpdSrv := NewServer(":0", Credentials{})

	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	mpdSrv.addr = listener.Addr().String()

	go func() {
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			mpdSrv.handleConnection(conn)
		}
	}()

	// Act
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to connect: %v", err)
	}
	defer conn.Close()

	reader := bufio.NewReader(conn)
	_, _ = reader.ReadString('\n')

	// status (OK) followed by unknown command (ACK) inside command list
	_, _ = conn.Write([]byte("command_list_begin\n"))
	_, _ = conn.Write([]byte("status\n"))
	_, _ = conn.Write([]byte("foobar\n"))
	_, _ = conn.Write([]byte("command_list_end\n"))

	conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	var response string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		response += line
	}

	// Assert: should contain the status output AND the ACK error
	if !strings.Contains(response, "state: stop") {
		t.Errorf("expected 'state: stop' in failed list, got:\n%s", response)
	}
	if !strings.Contains(response, "ACK") {
		t.Errorf("expected ACK for unknown command in failed list, got:\n%s", response)
	}
}

func TestIntegration_lsinfoServerError(t *testing.T) {
	// When getIndexes fails, lsinfo should return an ACK error.
	// Arrange - mock server that returns an error
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"subsonic-response": {"status": "failed", "error": {"code": 50, "text": "Internal server error"}}}`))
	}))
	defer mockSrv.Close()

	creds := Credentials{
		Username: "testuser",
		Password: "testpass",
		Server:   client.New(mockSrv.URL),
	}
	mpdSrv := NewServer(":0", creds)

	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	mpdSrv.addr = listener.Addr().String()

	go func() {
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			mpdSrv.handleConnection(conn)
		}
	}()

	// Act
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to connect: %v", err)
	}
	defer conn.Close()

	reader := bufio.NewReader(conn)
	_, _ = reader.ReadString('\n')

	_, _ = conn.Write([]byte("lsinfo\n"))

	var response string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		response += line
		if strings.HasPrefix(line, "ACK") {
			break
		}
	}

	// Assert
	if !strings.Contains(response, "ACK") {
		t.Errorf("expected ACK error when getIndexes fails, got:\n%s", response)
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
	// Arrange - mock the OpenSubsonic server
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"subsonic-response": {
				"status": "ok",
				"indexes": {
					"index": [
						{"name": "Z", "artist": [{"id": "1", "name": "Zebra"}]}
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
