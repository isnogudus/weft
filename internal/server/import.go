package server

import (
	"context"
	"errors"
	"net/http"

	"weft/internal/directory"
)

const (
	// maxImportRows caps the rows per import request. The client chunks well
	// below this (bcrypt time per row is the real cost); the cap only bounds a
	// single request's work.
	maxImportRows = 100
	// importMaxBodyBytes sizes the JSON body limit for maxImportRows rows with
	// aliases and extra attributes.
	importMaxBodyBytes = 2 << 20 // 2 MiB
)

// maxLookupKeys caps the keys of one POST /users/lookup. The client splits a
// larger question into several requests.
const maxLookupKeys = 2000

// handleLookupUsers answers which users already hold one of the posted uids,
// uid prefixes, mail addresses or uidNumbers. The import wizard asks it before
// the review: what it needs to know is whether its rows collide with anything,
// and for that the directory is searched for exactly these values instead of
// being read as a whole. The answer is advisory -- the import itself decides
// row by row.
func (s *Server) handleLookupUsers(w http.ResponseWriter, r *http.Request) {
	var req lookupUsersReq
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	q := directory.UserQuery{UIDs: req.UIDs, UIDPrefixes: req.UIDPrefixes, Mails: req.Mails, UIDNumbers: req.UIDNumbers}
	if q.Keys() > maxLookupKeys {
		writeError(w, http.StatusBadRequest, "too many lookup keys per request (max. 2000)")
		return
	}
	if q.Keys() == 0 {
		writeJSON(w, http.StatusOK, lookupUsersDTO{Users: []userDTO{}})
		return
	}
	s.withConn(w, r, func(c directory.Conn) {
		us, err := c.FindUsers(r.Context(), q)
		if err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, lookupUsersDTO{Users: toUserDTOs(us)})
	})
}

// handleImportUsers creates the posted rows one by one, reusing the exact
// single-create pipeline per row (validation, bcrypt, id allocation under
// allocMu), including what a row without a password gets instead. LDAP has no transactions: rows are independent, nothing is rolled
// back, and the authoritative outcome is the per-row result list. The batch
// always answers 200 once it ran; only a malformed request is a 400.
func (s *Server) handleImportUsers(w http.ResponseWriter, r *http.Request) {
	var req importReq
	if err := readJSONMax(w, r, &req, importMaxBodyBytes); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if len(req.Rows) == 0 {
		writeError(w, http.StatusBadRequest, "no rows")
		return
	}
	if len(req.Rows) > maxImportRows {
		writeError(w, http.StatusBadRequest, "too many rows per request (max. 100)")
		return
	}

	s.withConn(w, r, func(c directory.Conn) {
		results := make([]importResultDTO, 0, len(req.Rows))
		seen := make(map[string]bool, len(req.Rows))
		aborted := false
		for _, row := range req.Rows {
			res := importResultDTO{Row: row.Row, UID: row.UID}
			switch {
			case aborted:
				// An infrastructure failure hits every following row too; skip
				// them instead of burning a bcrypt hash per row. The client
				// resubmits error+skipped rows.
				res.Status = "skipped"
			case seen[row.UID]:
				res.Status = "invalid"
				res.Error = "duplicate uid in the file"
			default:
				seen[row.UID] = true
				res = s.importOne(r.Context(), c, row)
				if res.Status == "error" {
					aborted = true
				}
			}
			results = append(results, res)
		}
		noStore(w) // the results may carry activation tokens and passwords
		writeJSON(w, http.StatusOK, importRespDTO{Results: results})
	})
}

func (s *Server) importOne(ctx context.Context, c directory.Conn, row importRowReq) importResultDTO {
	res := importResultDTO{Row: row.Row, UID: row.UID}

	// Cheap conflict pre-check so an existing uid costs no bcrypt hash. A
	// create racing past it still surfaces as ErrAlreadyExists below.
	switch _, err := c.GetUser(ctx, row.UID); {
	case err == nil:
		res.Status = "exists"
		return res
	case !errors.Is(err, directory.ErrNotFound):
		res.Status = "error"
		res.Error = err.Error()
		return res
	}

	u, issued, err := s.svc.CreateUser(ctx, c, row.toNewUser())
	switch {
	case err == nil:
		res.Status = "created"
		d := toUserDTO(u)
		res.User = &d
		res.Activation = toActivationDTO(issued.Activation)
		res.Password = issued.Password
	case errors.Is(err, directory.ErrAlreadyExists):
		res.Status = "exists"
	case isDirError(err):
		res.Status = "error"
		res.Error = err.Error()
	default:
		res.Status = "invalid"
		res.Error = err.Error()
	}
	return res
}
