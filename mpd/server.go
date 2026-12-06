package mpd

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"

	"opensubsonic-mpd/client"
)

const (
	protocolVersion = "1.24.0"
	defaultPort     = "6600"
)

// Server is a minimal MPD-compatible server that exposes OpenSubsonic data.
type Server struct {
	addr      string
	creds     Credentials
	debug     bool
	indexes   []client.Index
	indexesMu sync.RWMutex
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

// LoadIndexes fetches the artist indexes from the OpenSubsonic server
// and caches them. This should be called once at startup so that
// lsinfo responds instantly without an HTTP roundtrip.
func (s *Server) LoadIndexes() error {
	indexes, err := s.creds.Server.GetIndexes(s.creds.Username, s.creds.Password)
	if err != nil {
		return fmt.Errorf("load indexes: %w", err)
	}
	s.indexesMu.Lock()
	s.indexes = indexes.Indexes
	s.indexesMu.Unlock()
	return nil
}

// SetIndexes sets the cached artist indexes (test helper).
func (s *Server) SetIndexes(indexes []client.Index) {
	s.indexesMu.Lock()
	s.indexes = indexes
	s.indexesMu.Unlock()
}

// cachedIndexes returns the cached artist indexes.
func (s *Server) cachedIndexes() []client.Index {
	s.indexesMu.RLock()
	defer s.indexesMu.RUnlock()
	return s.indexes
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
	writer := bufio.NewWriter(conn)

	// Send greeting
	writer.WriteString("OK MPD " + protocolVersion + "\n")
	writer.Flush()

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
			s.handleCommandList(writer, reader)
			continue
		}

		response := s.handleCommand(line)
		debugLog := strings.Join(response, "\n") + "\n"
		if s.debug {
			fmt.Fprintf(os.Stderr, "MPD sending: %d bytes\n", len(debugLog))
		}
		writer.WriteString(debugLog)
		if err := writer.Flush(); err != nil {
			fmt.Fprintf(os.Stderr, "MPD flush error: %v\n", err)
		}
	}
}

// handleCommandList processes batched commands between command_list_begin/end.
// Inside the list, commands produce no immediate response — only OK at end.
func (s *Server) handleCommandList(writer *bufio.Writer, reader *bufio.Reader) {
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
			writer.WriteString("OK\n")
			writer.Flush()
			return
		}

		// Commands inside the list get no immediate response.
		// We still parse them to maintain state (e.g., tagtypes),
		// but we don't accumulate responses for batched emission.
		s.handleCommand(line)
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
	indexes := s.cachedIndexes()

	var lines []string
	for _, idx := range indexes {
		for _, artist := range idx.Artist {
			lines = append(lines,
				"directory: "+artist.Name,
				"Last-Modified: 2023-12-22T06:24:04Z",
			)
		}
	}
	lines = append(lines, "OK")

	if s.debug {
		artistCount := 0
		for _, idx := range indexes {
			artistCount += len(idx.Artist)
		}
		fmt.Fprintf(os.Stderr, "MPD lsinfo: %d artists, %d lines\n", artistCount, len(lines))
	}

	return lines
}

func (s *Server) fetchIndexes() ([]client.Index, error) {
	result, err := s.creds.Server.GetIndexes(s.creds.Username, s.creds.Password)
	if err != nil {
		return nil, fmt.Errorf("getIndexes: %w", err)
	}
	return result.Indexes, nil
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
