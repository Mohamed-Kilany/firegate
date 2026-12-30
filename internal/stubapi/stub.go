// Package stubapi is a local demo/test API implementing every endpoint
// the example workspace exercises. It is not a mock server feature of
// FireGate; it exists so the gate can be demoed and tested offline.
package stubapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

type Server struct {
	mu       sync.Mutex
	users    map[int]map[string]any
	nextID   int
	jobs     map[string]int
	flakyHit int
}

func New() *Server {
	return &Server{
		users: map[int]map[string]any{
			1: {"id": 1, "name": "Alice Example", "email": "alice@example.com", "role": "tester"},
		},
		nextID: 100,
		jobs:   map[string]int{},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.route)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func errorBody(code, msg string, fields ...string) map[string]any {
	e := map[string]any{"code": code, "message": msg}
	if len(fields) > 0 {
		e["fields"] = fields
	}
	return map[string]any{"error": e}
}

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := r.URL.Path
	switch {
	case path == "/health":
		writeJSON(w, 200, map[string]any{"status": "ok"})
	case path == "/auth/login" && r.Method == "POST":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["email"] == "" || body["email"] == nil || body["password"] == "" || body["password"] == nil {
			writeJSON(w, 401, errorBody("BAD_CREDENTIALS", "email and password required"))
			return
		}
		writeJSON(w, 200, map[string]any{"accessToken": "stub-token-123", "tokenType": "Bearer"})
	case path == "/profile":
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			writeJSON(w, 401, errorBody("UNAUTHORIZED", "bearer token required"))
			return
		}
		writeJSON(w, 200, s.users[1])
	case path == "/oauth/token" && r.Method == "POST":
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_secret") == "" {
			writeJSON(w, 400, errorBody("INVALID_CLIENT", "client credentials required"))
			return
		}
		writeJSON(w, 200, map[string]any{"access_token": "oauth-stub-token", "token_type": "Bearer", "expires_in": 3600})
	case path == "/reports" || path == "/reports/daily":
		if path == "/reports/daily" {
			s.flakyHit++
			if s.flakyHit <= 2 {
				writeJSON(w, 502, errorBody("BAD_GATEWAY", "try again"))
				return
			}
		}
		if path == "/reports" && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			writeJSON(w, 401, errorBody("UNAUTHORIZED", "bearer token required"))
			return
		}
		writeJSON(w, 200, map[string]any{"report": "daily", "rows": 42})
	case path == "/exports" && r.Method == "POST":
		id := fmt.Sprintf("job-%d", len(s.jobs)+1)
		s.jobs[id] = 0
		writeJSON(w, 202, map[string]any{"id": id, "state": "pending"})
	case strings.HasPrefix(path, "/exports/"):
		id := strings.TrimPrefix(path, "/exports/")
		s.jobs[id]++
		state := "running"
		if s.jobs[id] >= 2 {
			state = "completed"
		}
		writeJSON(w, 200, map[string]any{"id": id, "state": state})
	case path == "/legacy/login" && r.Method == "POST":
		_ = r.ParseForm()
		if r.Form.Get("username") == "" {
			writeJSON(w, 401, errorBody("BAD_CREDENTIALS", "username required"))
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "stub-session", Path: "/"})
		writeJSON(w, 200, map[string]any{"status": "ok"})
	case strings.HasSuffix(path, "/avatar") && r.Method == "POST":
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			writeJSON(w, 400, errorBody("BAD_UPLOAD", err.Error()))
			return
		}
		writeJSON(w, 200, map[string]any{"status": "uploaded", "caption": r.FormValue("caption")})
	case path == "/users" && r.Method == "GET":
		s.listUsers(w, r)
	case path == "/users" && r.Method == "POST":
		s.createUser(w, r)
	case path == "/v1/users" && r.Method == "POST":
		s.createUser(w, r)
	case strings.HasPrefix(path, "/v1/users/"):
		s.userByID(w, r, strings.TrimPrefix(path, "/v1/users/"))
	case strings.HasPrefix(path, "/users/"):
		s.userByID(w, r, strings.TrimPrefix(path, "/users/"))
	default:
		writeJSON(w, 404, errorBody("NOT_FOUND", "no such route: "+path))
	}
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	cursor := r.URL.Query().Get("cursor")
	items := []map[string]any{
		{"id": 1, "name": "Alice Example", "email": "alice@example.com", "role": "tester"},
		{"id": 2, "name": "Bob Example", "email": "bob@example.com", "role": "viewer"},
	}
	if cursor == "" {
		writeJSON(w, 200, map[string]any{"items": items, "next": "/users?cursor=2"})
		return
	}
	writeJSON(w, 200, map[string]any{
		"items": []map[string]any{{"id": 3, "name": "Carol Example", "email": "carol@example.com", "role": "admin"}},
		"next":  nil,
	})
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	var fields []string
	name, _ := body["name"].(string)
	email, _ := body["email"].(string)
	if name == "" {
		fields = append(fields, "name")
	}
	if !strings.Contains(email, "@") {
		fields = append(fields, "email")
	}
	if len(fields) > 0 {
		writeJSON(w, 422, errorBody("VALIDATION", "invalid user", fields...))
		return
	}
	s.nextID++
	role, _ := body["role"].(string)
	if role == "" {
		role = "tester"
	}
	user := map[string]any{"id": s.nextID, "name": name, "email": email, "role": role}
	s.users[s.nextID] = user
	writeJSON(w, 201, user)
}

func (s *Server) userByID(w http.ResponseWriter, r *http.Request, idStr string) {
	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, 404, errorBody("USER_NOT_FOUND", "user not found"))
		return
	}
	user, ok := s.users[id]
	if !ok {
		writeJSON(w, 404, errorBody("USER_NOT_FOUND", "user not found"))
		return
	}
	switch r.Method {
	case "GET":
		writeJSON(w, 200, user)
	case "DELETE":
		delete(s.users, id)
		w.WriteHeader(204)
	case "PUT", "PATCH":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		for k, v := range body {
			user[k] = v
		}
		writeJSON(w, 200, user)
	default:
		writeJSON(w, 405, errorBody("METHOD_NOT_ALLOWED", r.Method))
	}
}
