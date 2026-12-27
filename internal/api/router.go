package api

import (
	"errors"
	"fmt"
	"joplin-go/internal/apperr"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type SubPath struct {
	ID     string
	Link   string
	Raw    string
	Schema string
}

type routeEntry struct {
	handler func(c *Ctx) error
	public  bool
}

type Router struct {
	routes   map[string]map[string]routeEntry
	a        *API
	basePath string
}

func (rt *Router) add(method, schema string, public bool, h func(c *Ctx) error) {
	if rt.routes[method] == nil {
		rt.routes[method] = map[string]routeEntry{}
	}
	rt.routes[method][schema] = routeEntry{handler: h, public: public}
}

func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if rt.basePath != "" {
		p := r.URL.Path
		if p == rt.basePath {
			r.URL.Path = "/"
		} else if strings.HasPrefix(p, rt.basePath+"/") {
			r.URL.Path = strings.TrimPrefix(p, rt.basePath)
		}
	}
	rt.handle(w, r)
}

func (rt *Router) handle(w http.ResponseWriter, r *http.Request) {
	c := newContext(rt.a, w, r)
	err := rt.dispatch(c)
	if err == nil {
		return
	}
	sendError(w, err)
}

func sendError(w http.ResponseWriter, err error) {
	var apiErr *apperr.APIError
	if errors.As(err, &apiErr) {
		writeJSON(w, apiErr.HTTPCode, apperr.ToPlain(apiErr))
		return
	}
	log.Printf("unexpected error: %v", err)
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": apperr.UnexpectedMessage(newErrorID())})
}

func compareSemver(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < 3; i++ {
		var va, vb int
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func (rt *Router) dispatch(c *Ctx) error {
	rawPath := c.r.URL.Path
	if !strings.HasPrefix(rawPath, "/") {
		return apperr.NotFound("Not Found")
	}

	if strings.HasPrefix(rawPath, "/api") {
		if minVer := c.r.Header.Get("X-API-MIN-VERSION"); minVer != "" {
			if compareSemver(c.a.S.Cfg.Version, minVer) < 0 {
				return apperr.PreconditionFailed(fmt.Sprintf("Joplin Server v%s is required but v%s is installed. Please upgrade Joplin Server.", minVer, c.a.S.Cfg.Version))
			}
		}
	}

	trimmed := strings.TrimPrefix(rawPath, "/")
	segments := strings.Split(trimmed, "/")
	if len(segments) < 2 || segments[0] != "api" {
		return apperr.NotFound("Not Found")
	}
	base := "api/" + segments[1]
	rest := strings.Join(segments[2:], "/")
	sub, err := parseSubPath(base, rest)
	if err != nil {
		return err
	}
	c.sub = sub

	methodRoutes, hasMethod := rt.routes[c.r.Method]
	if !hasMethod {
		return apperr.BadRequest(fmt.Sprintf("Not allowed: %s %s", c.r.Method, sub.Schema))
	}
	entry, ok := methodRoutes[sub.Schema]
	if !ok {
		return apperr.NotFound(fmt.Sprintf("Not found: %s %s", c.r.Method, sub.Schema))
	}

	sessionID := c.r.Header.Get("X-API-AUTH")
	if sessionID != "" {
		owner, err := c.a.S.SessionUser(c.a.S.DB, sessionID)
		if err != nil {
			return err
		}
		c.owner = owner
	}

	if !entry.public && c.owner == nil {
		if sessionID != "" {
			return apperr.Forbidden("Your session has expired. Please login again.")
		}
		return apperr.Forbidden("Forbidden")
	}

	if c.owner != nil && !c.owner.IsEnabled() {
		return apperr.Forbidden(fmt.Sprintf("This account is disabled. Please login to %s for more information.", c.a.S.Cfg.BaseURL))
	}

	return entry.handler(c)
}

func parseSubPath(base, rest string) (SubPath, error) {
	p := trimSlashes(rest)
	out := SubPath{Raw: rest}
	colon1 := strings.Index(p, ":")
	if colon1 > 0 {
		colon2rel := strings.Index(p[colon1+1:], ":")
		if colon2rel < 0 {
			return out, apperr.BadRequest(fmt.Sprintf("Invalid path format: %s", p))
		}
		colon2 := colon1 + 1 + colon2rel
		decoded, err := url.PathUnescape(p[:colon2+1])
		if err != nil {
			return out, apperr.BadRequest("Invalid path format")
		}
		out.ID = decoded
		out.Link = strings.TrimLeft(p[colon2+1:], "/")
	} else {
		parts := strings.Split(p, "/")
		decoded, err := url.PathUnescape(parts[0])
		if err != nil {
			return out, apperr.BadRequest("Invalid path format")
		}
		out.ID = decoded
		if len(parts) >= 2 {
			out.Link = parts[1]
		}
	}
	schema := base
	if out.ID != "" {
		schema += "/:id"
	}
	if out.Link != "" {
		schema += "/" + out.Link
	}
	out.Schema = schema
	return out, nil
}
