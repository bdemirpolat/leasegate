package testidp

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"slices"
	"strconv"
	"testing"
)

// directoryToken opens the fake directory APIs.
const directoryToken = "directory-token"

// Directory is what the fake Microsoft Graph and Google Directory APIs serve.
type Directory struct {
	Groups  []Group
	Loners  []string // users who are in no group
	Blocked []string // users who may not log in any more
	Deleted []string // users who are gone
	Status  int      // if set, every read fails with it
}

// Group is one group of the fake directory.
type Group struct {
	ID, Name string
	Members  []string
}

// SetDirectory replaces the content of the fake directory.
func (s *Server) SetDirectory(d Directory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.directory = d
}

// ServiceAccountKey returns a Google key file that the fake accepts.
func (s *Server) ServiceAccountKey(t *testing.T) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(s.key)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]string{"client_email": "jit@test.iam.gserviceaccount.com",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// handleDirectory adds the two directory APIs. Both return one group per page,
// so the paging code runs.
func (s *Server) handleDirectory(mux *http.ServeMux) {
	read := func(pattern string, h func(http.ResponseWriter, *http.Request, Directory)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			d := s.directory
			s.mu.Unlock()
			switch {
			case r.Header.Get("Authorization") != "Bearer "+directoryToken:
				w.WriteHeader(http.StatusUnauthorized)
			case d.Status != 0:
				w.WriteHeader(d.Status)
			default:
				h(w, r, d)
			}
		})
	}
	page := func(r *http.Request, name string, d Directory) (groups []Group, next string) {
		i, _ := strconv.Atoi(r.URL.Query().Get(name)) // empty is the first page
		if i+1 < len(d.Groups) {
			next = strconv.Itoa(i + 1)
		}
		if i < len(d.Groups) {
			groups = d.Groups[i : i+1]
		}
		return groups, next
	}
	// people are the members of all groups and the loners, each once. A user's
	// email is its ID, its name is "Name of <ID>".
	people := func(d Directory) []string {
		var ids []string
		for _, g := range d.Groups {
			ids = append(ids, g.Members...)
		}
		ids = append(ids, d.Loners...)
		slices.Sort(ids)
		return slices.DeleteFunc(slices.Compact(ids), func(id string) bool { return slices.Contains(d.Deleted, id) })
	}
	members := func(r *http.Request, d Directory) []string {
		for _, g := range d.Groups {
			if g.ID == r.PathValue("id") {
				return g.Members
			}
		}
		return nil
	}

	read("GET /v1.0/groups", func(w http.ResponseWriter, r *http.Request, d Directory) {
		groups, next := page(r, "page", d)
		res := map[string]any{}
		list := []map[string]any{}
		for _, g := range groups {
			list = append(list, map[string]any{"id": g.ID, "displayName": g.Name})
		}
		res["value"] = list
		if next != "" {
			res["@odata.nextLink"] = s.URL + "/v1.0/groups?page=" + next
		}
		writeJSON(w, res)
	})
	read("GET /v1.0/groups/{id}/transitiveMembers", func(w http.ResponseWriter, r *http.Request, d Directory) {
		list := []map[string]any{{"@odata.type": "#microsoft.graph.group", "id": "a-nested-group"}}
		for _, m := range members(r, d) {
			list = append(list, map[string]any{"@odata.type": "#microsoft.graph.user", "id": m,
				"accountEnabled": !slices.Contains(d.Blocked, m)})
		}
		writeJSON(w, map[string]any{"value": list})
	})
	read("GET /v1.0/users", func(w http.ResponseWriter, _ *http.Request, d Directory) {
		list := []map[string]any{}
		for _, id := range people(d) {
			list = append(list, map[string]any{"id": id, "displayName": "Name of " + id, "mail": id,
				"accountEnabled": !slices.Contains(d.Blocked, id)})
		}
		writeJSON(w, map[string]any{"value": list})
	})

	read("GET /admin/directory/v1/groups", func(w http.ResponseWriter, r *http.Request, d Directory) {
		groups, next := page(r, "pageToken", d)
		list := []map[string]any{}
		for _, g := range groups {
			list = append(list, map[string]any{"id": g.ID, "name": g.Name})
		}
		writeJSON(w, map[string]any{"groups": list, "nextPageToken": next})
	})
	read("GET /admin/directory/v1/groups/{id}/members", func(w http.ResponseWriter, r *http.Request, d Directory) {
		list := []map[string]any{}
		for _, m := range members(r, d) {
			status := "ACTIVE"
			if slices.Contains(d.Blocked, m) {
				status = "SUSPENDED"
			}
			list = append(list, map[string]any{"id": m, "type": "USER", "status": status})
		}
		writeJSON(w, map[string]any{"members": list})
	})
	read("GET /admin/directory/v1/users", func(w http.ResponseWriter, _ *http.Request, d Directory) {
		list := []map[string]any{}
		for _, id := range people(d) {
			list = append(list, map[string]any{"id": id, "primaryEmail": id, "name": map[string]string{"fullName": "Name of " + id},
				"suspended": slices.Contains(d.Blocked, id)})
		}
		writeJSON(w, map[string]any{"users": list})
	})
}
