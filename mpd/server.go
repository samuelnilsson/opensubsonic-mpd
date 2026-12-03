package mpd

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strings"

	"opensubsonic-mpd/client"
)

const (
	protocolVersion = "1.24.0"
	defaultPort     = "6600"
)

// Server is a minimal MPD-compatible server that exposes OpenSubsonic data.
type Server struct {
	addr  string
	creds Credentials
	debug bool
}

// Credentials holds the OpenSubsonic auth credentials needed by the MPD server.
type Credentials struct {
	Username string
	Password string
	Server   *client.Server
}

// NewServer creates a new MPD server listening on the given address.
func NewServer(addr string, creds Credentials) *Server {
	if addr == "" {
		addr = ":" + defaultPort
	}
	return &Server{addr: addr, creds: creds}
}

// SetDebug enables debug logging of incoming commands.
func (s *Server) SetDebug(enabled bool) {
	s.debug = enabled
}

// ListenAndServe starts the MPD server and blocks until the listener fails.
func (s *Server) ListenAndServe() error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("mpd listen: %w", err)
	}
	defer ln.Close()

	fmt.Printf("MPD server listening on %s\n", ln.Addr())

	for {
		conn, err := ln.Accept()
		if err != nil {
			return fmt.Errorf("mpd accept: %w", err)
		}
		go s.handleConnection(conn)
	}
}

// handleConnection processes a single MPD client connection.
func (s *Server) handleConnection(conn net.Conn) {
	defer conn.Close()

	reader := bufio.NewReader(conn)

	// Send greeting
	conn.Write([]byte("OK MPD " + protocolVersion + "\n"))

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return // client disconnected
		}

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		if s.debug {
			fmt.Fprintf(os.Stderr, "MPD recv: %s\n", line)
		}

		// Command list support: batch commands between begin/end
		if line == "command_list_begin" {
			s.handleCommandList(conn, reader)
			continue
		}

		response := s.handleCommand(line)
		conn.Write([]byte(strings.Join(response, "\n") + "\n"))
	}
}

// handleCommandList processes batched commands between command_list_begin/end.
func (s *Server) handleCommandList(conn net.Conn, reader *bufio.Reader) {
	var responses []string
	failed := false

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		if s.debug {
			fmt.Fprintf(os.Stderr, "MPD recv: %s\n", line)
		}

		if line == "command_list_end" {
			// Return all accumulated responses
			for _, r := range responses {
				conn.Write([]byte(r + "\n"))
			}
			// End with OK (or ACK if any command failed)
			if failed {
				conn.Write([]byte("ACK [0@0] {} error\n"))
			} else {
				conn.Write([]byte("OK\n"))
			}
			return
		}

		resp := s.handleCommand(line)
		for _, r := range resp {
			responses = append(responses, r)
			if strings.HasPrefix(r, "ACK") {
				failed = true
			}
		}
	}
}

// handleCommand parses and dispatches a single MPD command.
func (s *Server) handleCommand(raw string) []string {
	parts := strings.Fields(raw)
	if len(parts) == 0 {
		return s.errorResponse("", "No command given")
	}

	command := parts[0]
	args := parts[1:]

	switch command {
	// Connection
	case "close":
		return []string{"OK"}
	case "password":
		// Accept any password — we auth at startup
		return []string{"OK"}
	case "ping":
		return []string{"OK"}

	// Status
	case "status":
		return s.cmdStatus()
	case "stats":
		return s.cmdStats()
	case "idle":
		return []string{"OK"}
	case "noidle":
		return []string{"OK"}
	case "currentsong":
		// No playback yet
		return []string{"OK"}

	// Music database
	case "lsinfo", "ls":
		return s.cmdLsinfo(args)
	case "list":
		return s.cmdList(args)
	case "find":
		return s.cmdFind(args, false)
	case "search":
		return s.cmdFind(args, true)
	case "update":
		return []string{"updating_db: 0", "OK"}

	// Playlist / playback stubs
	case "playlist", "playlistinfo", "songlist":
		return []string{"OK"}
	case "consume", "random", "repeat", "single":
		return []string{"OK"}
	case "replay_gain":
		return []string{"OK"}
	case "pause":
		return []string{"OK"}
	case "play", "stop", "next", "prev":
		return []string{"OK"}
	case "volume", "getvolume", "setvolume":
		return []string{"OK"}
	case "crossfade":
		return []string{"OK"}
	case "outputs", "outputid":
		return []string{"OK"}
	case "enableoutput", "disableoutput", "output":
		return []string{"OK"}
	case "add", "addid", "clear", "delete", "deleteid", "move", "swap":
		return []string{"OK"}
	case "save", "load":
		return []string{"OK"}
	case "kill":
		return s.errorResponse("kill", "Permission denied")

	// Reflection
	case "config":
		return []string{"OK"}
	case "commands", "notcommands":
		return []string{"OK"}

	// Tagtypes
	case "tagtypes":
		// No tag types — return empty
		return []string{"OK"}

	// Sticker stub
	case "sticker":
		return s.errorResponse("sticker", "Not implemented")

	default:
		return s.errorResponse(command, "unknown command")
	}
}

// --- Command handlers ---

func (s *Server) cmdStatus() []string {
	return []string{
		"volume: 100",
		"repeat: 0",
		"random: 0",
		"single: 0",
		"consume: 0",
		"playlist: 0",
		"playlistlength: 0",
		"state: stop",
		"song: 0",
		"songid: 0",
		"OK",
	}
}

func (s *Server) cmdStats() []string {
	// Count artists from getIndexes
	artists, err := s.countArtists()
	if err != nil {
		artists = 0
	}
	return []string{
		"artists: " + fmt.Sprintf("%d", artists),
		"songs: 0",
		"uptime: 0",
		"db_playtime: 0",
		"OK",
	}
}

func (s *Server) cmdLsinfo(args []string) []string {
	// lsinfo with no args or empty path → list artists at root
	// We don't recurse into artists (no playback yet), just return them as dirs.
	indexes, err := s.fetchIndexes()
	if err != nil {
		return s.errorResponse("lsinfo", err.Error())
	}

	var lines []string
	for _, idx := range indexes {
		for _, artist := range idx.Artist {
			lines = append(lines, "directory: "+artist.Name)
		}
	}
	lines = append(lines, "OK")
	return lines
}

func (s *Server) cmdList(args []string) []string {
	// list [TYPE] [FILTER] — stub: return same artist list
	// Real implementation would filter by the requested tag type
	return s.cmdLsinfo(args)
}

func (s *Server) cmdFind(args []string, fuzzy bool) []string {
	// find/search — stub: return OK with no results
	return []string{"OK"}
}

// --- Helpers ---

func (s *Server) errorResponse(command string, msg string) []string {
	return []string{
		fmt.Sprintf("ACK [%d@0] {%s} %s", 5, command, msg),
	}
}

func (s *Server) fetchIndexes() ([]client.Index, error) {
	result, err := s.creds.Server.GetIndexes(s.creds.Username, s.creds.Password)
	if err != nil {
		return nil, fmt.Errorf("getIndexes: %w", err)
	}
	return result.Indexes, nil
}

func (s *Server) countArtists() (int, error) {
	if s.creds.Server == nil {
		return 0, nil
	}
	indexes, err := s.fetchIndexes()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, idx := range indexes {
		count += len(idx.Artist)
	}
	return count, nil
}
