package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"joplin-go/internal/apperr"
	"joplin-go/internal/contentutil"
	"joplin-go/internal/model"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type Ctx struct {
	a           *API
	w           http.ResponseWriter
	r           *http.Request
	sub         SubPath
	owner       *model.User
	fields      map[string]any
	fileContent []byte
	hasFile     bool
	bodyParsed  bool
	ip          string
}

func newContext(a *API, w http.ResponseWriter, r *http.Request) *Ctx {
	ip := r.Header.Get("X-Real-IP")
	if ip == "" {
		host := r.RemoteAddr
		if idx := strings.LastIndex(host, ":"); idx >= 0 {
			host = host[:idx]
		}
		ip = host
	}
	return &Ctx{a: a, w: w, r: r, ip: ip}
}

func (c *Ctx) json(v any) error {
	writeJSON(c.w, http.StatusOK, v)
	return nil
}

func (c *Ctx) empty() error {
	c.w.WriteHeader(http.StatusOK)
	return nil
}

func (c *Ctx) requireOwner() error {
	if c.owner == nil {
		return apperr.Forbidden("Forbidden")
	}
	return nil
}

func readBodyLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, apperr.PayloadTooLarge(fmt.Sprintf("Request body is over the limit (%d bytes)", limit))
	}
	return data, nil
}

func (c *Ctx) parseBody() error {
	if c.bodyParsed {
		return nil
	}
	c.bodyParsed = true
	c.fields = map[string]any{}
	if c.r.Body == nil {
		return nil
	}
	ct := c.r.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil || mediaType == "" {
		mediaType = strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	}

	switch {
	case mediaType == "application/json":
		raw, err := readBodyLimited(c.r.Body, maxBufferedBody)
		if err != nil {
			return err
		}
		if len(raw) == 0 {
			return nil
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			return apperr.BadRequest("Could not parse JSON body")
		}
		if m != nil {
			c.fields = m
		}
	case mediaType == "application/x-www-form-urlencoded":
		raw, err := readBodyLimited(c.r.Body, maxBufferedBody)
		if err != nil {
			return err
		}
		values, err := url.ParseQuery(string(raw))
		if err != nil {
			return apperr.BadRequest("Could not parse form body")
		}
		for k, vs := range values {
			if len(vs) > 0 {
				c.fields[k] = vs[0]
			}
		}
	case strings.HasPrefix(mediaType, "multipart/form-data"):
		if err := c.r.ParseMultipartForm(maxBufferedBody); err != nil {
			return apperr.BadRequest("Could not parse form")
		}
		for k, vs := range c.r.MultipartForm.Value {
			if len(vs) > 0 {
				c.fields[k] = vs[0]
			}
		}
		if files := c.r.MultipartForm.File["file"]; len(files) > 0 {
			f, err := files[0].Open()
			if err != nil {
				return err
			}
			data, err := readBodyLimited(f, 500*1024*1024)
			f.Close()
			if err != nil {
				return err
			}
			c.fileContent = data
			c.hasFile = true
		}
	default:
		raw, err := readBodyLimited(c.r.Body, 500*1024*1024)
		if err != nil {
			return err
		}
		c.fileContent = raw
		c.hasFile = true
	}
	return nil
}

func (c *Ctx) fieldStr(name string) string {
	if c.fields == nil {
		return ""
	}
	v, ok := c.fields[name]
	if !ok || v == nil {
		return ""
	}
	return valueToString(v)
}

func (c *Ctx) fieldInt(name string) (int, bool) {
	if c.fields == nil {
		return 0, false
	}
	v, ok := c.fields[name]
	if !ok || v == nil {
		return 0, false
	}
	switch t := v.(type) {
	case json.Number:
		n, err := t.Int64()
		if err != nil {
			f, ferr := t.Float64()
			if ferr != nil {
				return 0, true
			}
			return int(f), true
		}
		return int(n), true
	case string:
		n, err := strconv.Atoi(t)
		if err != nil {
			return 0, true
		}
		return n, true
	case float64:
		return int(t), true
	}
	return 0, true
}

func (c *Ctx) respondItemContent(item *model.Item, content []byte) error {
	headers := contentutil.SafeHeaders(item.MimeType, item.Name)
	c.w.Header().Set("Content-Type", headers["mime"])
	c.w.Header().Set("Content-Disposition", headers["contentDisposition"])
	c.w.Header().Set("Content-Security-Policy", headers["contentSecurityPolicy"])
	c.w.Header().Set("X-Content-Type-Options", headers["xContentTypeOptions"])
	c.w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	c.w.WriteHeader(http.StatusOK)
	if item.JopType > 0 {
		_, err := c.w.Write(content)
		return err
	}
	_, err := c.w.Write(content)
	return err
}

func parsePaginationFromQuery(c *Ctx) (limit, page int, orderBy, orderDir string, err error) {
	q := c.r.URL.Query()
	limit = 100
	page = 1
	orderBy = "updated_time"
	orderDir = "desc"

	if cur := q.Get("cursor"); cur != "" {
		decoded, derr := base64.StdEncoding.DecodeString(cur)
		if derr != nil {
			return 0, 0, "", "", apperr.BadRequest("Invalid cursor")
		}
		var p struct {
			Limit int `json:"limit"`
			Page  int `json:"page"`
			Order []struct {
				By  string `json:"by"`
				Dir string `json:"dir"`
			} `json:"order"`
		}
		if jerr := json.Unmarshal(decoded, &p); jerr != nil {
			return 0, 0, "", "", apperr.BadRequest("Invalid cursor")
		}
		limit = p.Limit
		page = p.Page + 1
		if len(p.Order) > 0 {
			orderBy = p.Order[0].By
			orderDir = p.Order[0].Dir
		}
	} else {
		if v := q.Get("limit"); v != "" {
			n, aerr := strconv.Atoi(v)
			if aerr != nil {
				return 0, 0, "", "", apperr.BadRequest(fmt.Sprintf("Limit out of bond: %s", v))
			}
			limit = n
		}
		if v := q.Get("page"); v != "" {
			n, aerr := strconv.Atoi(v)
			if aerr != nil {
				return 0, 0, "", "", apperr.BadRequest(fmt.Sprintf("Invalid page number: %s", v))
			}
			page = n
		}
		if v := q.Get("order_by"); v != "" {
			orderBy = v
		}
		if v := q.Get("order_dir"); v != "" {
			orderDir = v
		}
	}

	if limit < 0 || limit > 100 {
		return 0, 0, "", "", apperr.BadRequest(fmt.Sprintf("Limit out of bond: %d", limit))
	}
	if page <= 0 {
		return 0, 0, "", "", apperr.BadRequest(fmt.Sprintf("Invalid page number: %d", page))
	}
	if !regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`).MatchString(orderBy) {
		return 0, 0, "", "", apperr.BadRequest(fmt.Sprintf("Invalid order_by parameter: %s", orderBy))
	}
	if orderDir != "asc" && orderDir != "desc" {
		return 0, 0, "", "", apperr.BadRequest(fmt.Sprintf("Invalid order_dir parameter: %s", orderDir))
	}
	return limit, page, orderBy, orderDir, nil
}

func intFromAny(v any) int64 {
	switch t := v.(type) {
	case json.Number:
		n, err := t.Int64()
		if err == nil {
			return n
		}
		f, _ := t.Float64()
		return int64(f)
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	case float64:
		return int64(t)
	case int:
		return int64(t)
	case int64:
		return t
	}
	return 0
}
