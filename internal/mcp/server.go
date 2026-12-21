package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/version"
)

const (
	defaultProtocolVersion = "2024-11-05"
	maxScannerTokenSize    = 10 * 1024 * 1024

	errCodeParse            = -32700
	errCodeInvalidRequest   = -32600
	errCodeMethodNotFound   = -32601
	errCodeInvalidParams    = -32602
	errCodeInternal         = -32603
	errCodeResourceNotFound = -32002
)

// Dependencies wires the domain services and I/O streams used by the MCP server.
type Dependencies struct {
	Projects   *service.ProjectService
	Cycles     *service.CycleService
	Tasks      *service.TaskService
	Timers     *service.TimerService
	Labels     *service.LabelService
	Checklists *service.ChecklistService
	Notes      *service.NoteService
	Agenda     *service.AgendaService
	Goals      *service.GoalService
	Budgets    *service.BudgetService
	Relations  *service.RelationService
	Reports    *service.ReportService
	Reviews    *service.ReviewService
	Sync       *service.SyncService
	Version    string
	// Clock and Location are optional; they make due-date filters deterministic.
	Clock    func() time.Time
	Location *time.Location
	In       io.Reader
	Out      io.Writer
	Err      io.Writer
}

// Server implements a Model Context Protocol (JSON-RPC 2.0) server over stdio.
type Server struct {
	projects   *service.ProjectService
	cycles     *service.CycleService
	tasks      *service.TaskService
	timers     *service.TimerService
	labels     *service.LabelService
	checklists *service.ChecklistService
	notes      *service.NoteService
	agenda     *service.AgendaService
	goals      *service.GoalService
	budgets    *service.BudgetService
	relations  *service.RelationService
	reports    *service.ReportService
	reviews    *service.ReviewService
	syncSvc    *service.SyncService
	version    string
	clock      func() time.Time
	location   *time.Location

	in          io.Reader
	out         io.Writer
	err         io.Writer
	outMu       sync.Mutex
	initialized bool

	toolDefs     []toolDefinition
	toolHandlers map[string]toolHandler
}

// NewServer constructs an MCP stdio server from the given service dependencies.
func NewServer(deps Dependencies) (*Server, error) {
	if deps.Projects == nil || deps.Cycles == nil || deps.Tasks == nil || deps.Timers == nil {
		return nil, errors.New("mcp server requires Projects, Cycles, Tasks, and Timers services")
	}

	in := deps.In
	if in == nil {
		in = os.Stdin
	}
	out := deps.Out
	if out == nil {
		out = os.Stdout
	}
	errOut := deps.Err
	if errOut == nil {
		errOut = os.Stderr
	}
	ver := strings.TrimSpace(deps.Version)
	if ver == "" {
		ver = version.Current().Version
	}

	clock := deps.Clock
	if clock == nil {
		clock = time.Now
	}
	location := deps.Location
	if location == nil {
		location = time.Local
	}

	s := &Server{
		projects:   deps.Projects,
		cycles:     deps.Cycles,
		tasks:      deps.Tasks,
		timers:     deps.Timers,
		labels:     deps.Labels,
		checklists: deps.Checklists,
		notes:      deps.Notes,
		agenda:     deps.Agenda,
		goals:      deps.Goals,
		budgets:    deps.Budgets,
		relations:  deps.Relations,
		reports:    deps.Reports,
		reviews:    deps.Reviews,
		syncSvc:    deps.Sync,
		version:    ver,
		clock:      clock,
		location:   location,
		in:         in,
		out:        out,
		err:        errOut,
	}
	s.registerTools()
	return s, nil
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type initializeParams struct {
	ProtocolVersion string `json:"protocolVersion"`
}

type initializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    serverCapabilities `json:"capabilities"`
	ServerInfo      serverInfo         `json:"serverInfo"`
}

type serverCapabilities struct {
	Tools     *toolsCapability     `json:"tools,omitempty"`
	Resources *resourcesCapability `json:"resources,omitempty"`
}

type toolsCapability struct {
	ListChanged bool `json:"listChanged"`
}

type resourcesCapability struct {
	Subscribe   bool `json:"subscribe"`
	ListChanged bool `json:"listChanged"`
}

type serverInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type toolsListResult struct {
	Tools []toolDefinition `json:"tools"`
}

type toolsCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolsCallResult struct {
	Content []textContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// Serve reads line-delimited JSON-RPC 2.0 requests from In and writes responses to Out.
func (s *Server) Serve(ctx context.Context) error {
	scanner := bufio.NewScanner(s.in)
	scanner.Buffer(make([]byte, 64*1024), maxScannerTokenSize)

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}

		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		s.handleRawMessage(ctx, line)
	}

	if err := scanner.Err(); err != nil {
		s.logf("mcp scanner error: %v", err)
		return err
	}
	return nil
}

func (s *Server) handleRawMessage(ctx context.Context, raw []byte) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		s.writeError(json.RawMessage("null"), errCodeParse, "parse error", err.Error())
		return
	}

	id := bytes.TrimSpace(req.ID)
	isNotification := len(id) == 0

	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		respID := id
		if len(respID) == 0 {
			respID = json.RawMessage("null")
		}
		s.writeError(respID, errCodeInvalidRequest, "invalid JSON-RPC 2.0 request", nil)
		return
	}

	switch req.Method {
	case "initialize":
		if isNotification {
			return
		}
		var params initializeParams
		if len(bytes.TrimSpace(req.Params)) > 0 && string(bytes.TrimSpace(req.Params)) != "null" {
			if err := json.Unmarshal(req.Params, &params); err != nil {
				s.writeError(id, errCodeInvalidParams, "invalid initialize params", err.Error())
				return
			}
		}
		s.writeResult(id, initializeResult{
			ProtocolVersion: negotiateProtocolVersion(params.ProtocolVersion),
			Capabilities: serverCapabilities{
				Tools:     &toolsCapability{ListChanged: false},
				Resources: &resourcesCapability{Subscribe: false, ListChanged: false},
			},
			ServerInfo: serverInfo{
				Name:    "t3",
				Version: s.version,
			},
		})

	case "notifications/initialized":
		s.initialized = true

	case "ping":
		if isNotification {
			return
		}
		s.writeResult(id, map[string]any{})

	case "tools/list":
		if isNotification {
			return
		}
		s.writeResult(id, toolsListResult{Tools: s.toolDefs})

	case "resources/list":
		if isNotification {
			return
		}
		s.writeResult(id, s.handleResourcesList())

	case "resources/read":
		if isNotification {
			return
		}
		var params resourceReadParams
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
			s.writeError(id, errCodeInvalidParams, "invalid resources/read params: uri is required", nil)
			return
		}
		res, err := s.handleResourcesRead(ctx, params.URI)
		if err != nil {
			code := errCodeInternal
			if errors.Is(err, errResourceNotFound) {
				code = errCodeResourceNotFound
			}
			s.writeError(id, code, err.Error(), nil)
			return
		}
		s.writeResult(id, res)

	case "tools/call":
		if isNotification {
			return
		}
		var params toolsCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			s.writeError(id, errCodeInvalidParams, "invalid tools/call params", nil)
			return
		}
		handler, ok := s.toolHandlers[params.Name]
		if !ok {
			s.writeError(id, errCodeInvalidParams, fmt.Sprintf("unknown tool %q", params.Name), nil)
			return
		}

		args := bytes.TrimSpace(params.Arguments)
		if len(args) == 0 || string(args) == "null" {
			args = json.RawMessage("{}")
		}

		out, err := handler(ctx, args)
		if err != nil {
			var invalidArgs *invalidToolArgsError
			if errors.As(err, &invalidArgs) {
				s.writeError(id, errCodeInvalidParams, invalidArgs.Error(), nil)
				return
			}
			s.writeResult(id, toolsCallResult{
				Content: []textContent{{Type: "text", Text: err.Error()}},
				IsError: true,
			})
			return
		}

		encoded, err := json.Marshal(out)
		if err != nil {
			s.logf("mcp marshal tool output error: %v", err)
			s.writeResult(id, toolsCallResult{
				Content: []textContent{{Type: "text", Text: fmt.Sprintf("failed to encode tool response: %v", err)}},
				IsError: true,
			})
			return
		}

		s.writeResult(id, toolsCallResult{
			Content: []textContent{{Type: "text", Text: string(encoded)}},
			IsError: false,
		})

	default:
		if strings.HasPrefix(req.Method, "notifications/") || isNotification {
			return
		}
		s.writeError(id, errCodeMethodNotFound, fmt.Sprintf("method not found: %s", req.Method), nil)
	}
}

func negotiateProtocolVersion(clientVersion string) string {
	switch strings.TrimSpace(clientVersion) {
	case "2024-11-05", "2025-03-26", "2025-06-18":
		return strings.TrimSpace(clientVersion)
	default:
		return defaultProtocolVersion
	}
}

func (s *Server) writeResult(id json.RawMessage, result any) {
	s.writeResponse(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	})
}

func (s *Server) writeError(id json.RawMessage, code int, message string, data any) {
	s.writeResponse(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error: &rpcError{
			Code:    code,
			Message: message,
			Data:    data,
		},
	})
}

func (s *Server) writeResponse(resp rpcResponse) {
	s.outMu.Lock()
	defer s.outMu.Unlock()

	enc := json.NewEncoder(s.out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(resp); err != nil {
		s.logf("mcp write response error: %v", err)
	}
}

func (s *Server) logf(format string, args ...any) {
	if s.err == nil {
		return
	}
	_, _ = fmt.Fprintf(s.err, format+"\n", args...)
}
