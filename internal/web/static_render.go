package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Agent pages are static in Web. No browser script, external resource, or
// desktop-only render check is needed to display their text and layout.
const staticRenderCSP = "sandbox; default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; media-src 'none'; form-action 'none'; base-uri 'none'; worker-src 'none'; prefetch-src 'none'; frame-ancestors 'self'"

const maxStaticRenderBytes = 26 << 20

func isStaticRenderPath(method, path string) bool {
	if method != http.MethodGet {
		return false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	return len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sessions" && parts[3] != "" && parts[4] == "renders" && parts[5] != "" && parts[5] != "check"
}

func (s *Server) proxyStaticRender(w http.ResponseWriter, r *http.Request) {
	// Upstream ETags describe a different document. Revalidate the transformed
	// bytes here, including when the browser sent an old daemon ETag.
	clientETag := r.Header.Get("If-None-Match")
	r.Header.Del("If-None-Match")
	r.Header.Del("If-Modified-Since")
	r.Header.Del("Accept-Encoding")
	rec := httptest.NewRecorder()
	proxy := *s.proxy
	modify := proxy.ModifyResponse
	proxy.ModifyResponse = func(response *http.Response) error {
		if modify != nil {
			if err := modify(response); err != nil {
				return err
			}
		}
		// The transport has already decompressed ordinary gzip responses. Limit
		// what ReverseProxy reads into the recorder, then close the real body.
		response.Body = limitedRenderBody{Reader: io.LimitReader(response.Body, maxStaticRenderBytes+1), Closer: response.Body}
		return nil
	}
	proxy.ServeHTTP(rec, r)
	response := rec.Result()
	defer response.Body.Close()
	if rec.Body.Len() > maxStaticRenderBytes {
		http.Error(w, "render unavailable", http.StatusBadGateway)
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK || mediaErr != nil || mediaType != "text/html" {
		copyProxyResponse(w, rec)
		return
	}
	if response.Header.Get("Content-Encoding") != "" {
		http.Error(w, "render unavailable", http.StatusBadGateway)
		return
	}
	page, err := staticRenderPage(rec.Body.Bytes())
	if err != nil {
		http.Error(w, "render unavailable", http.StatusBadGateway)
		return
	}
	hash := sha256.Sum256(page)
	etag := `"web-static-` + base64.RawURLEncoding.EncodeToString(hash[:]) + `"`
	// Do not copy upstream navigation or resource-opening headers (Refresh,
	// Link, Location, etc.) onto an agent-controlled page.
	w.Header().Set("Content-Security-Policy", staticRenderCSP)
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("X-DNS-Prefetch-Control", "off")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("ETag", etag)
	if matchesStaticETag(clientETag, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(page)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page)
}

type limitedRenderBody struct {
	io.Reader
	io.Closer
}

func matchesStaticETag(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == etag || candidate == "*" || strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}

func copyProxyResponse(w http.ResponseWriter, rec *httptest.ResponseRecorder) {
	for key, values := range rec.Header() {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

var staticRenderTags = map[string]bool{
	"html": true, "head": true, "body": true, "title": true, "style": true,
	"div": true, "span": true, "p": true, "br": true, "hr": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"main": true, "section": true, "article": true, "header": true, "footer": true,
	"table": true, "caption": true, "thead": true, "tbody": true, "tfoot": true,
	"tr": true, "th": true, "td": true, "colgroup": true, "col": true,
	"ul": true, "ol": true, "li": true, "dl": true, "dt": true, "dd": true,
	"pre": true, "code": true, "strong": true, "em": true, "b": true, "i": true,
	"u": true, "small": true, "sub": true, "sup": true, "blockquote": true,
	"img": true, "a": true,
}

func staticRenderPage(source []byte) ([]byte, error) {
	doc, err := html.Parse(bytes.NewReader(source))
	if err != nil {
		return nil, err
	}
	scrubStaticNode(doc)
	var out bytes.Buffer
	if err := html.Render(&out, doc); err != nil {
		return nil, err
	}
	if out.Len() > maxStaticRenderBytes {
		return nil, errors.New("render too large")
	}
	return out.Bytes(), nil
}

func scrubStaticNode(parent *html.Node) {
	for child := parent.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == html.CommentNode || (child.Type == html.ElementNode && (child.Namespace != "" || !staticRenderTags[child.Data])) {
			parent.RemoveChild(child)
			child = next
			continue
		}
		if child.Type == html.ElementNode {
			if child.Data == "style" && !safeStaticCSS(child.FirstChild) {
				parent.RemoveChild(child)
				child = next
				continue
			}
			attrs := child.Attr[:0]
			for _, attr := range child.Attr {
				if safeStaticAttribute(child.Data, attr) {
					attrs = append(attrs, attr)
				}
			}
			child.Attr = attrs
		}
		scrubStaticNode(child)
		child = next
	}
}

func safeStaticCSS(node *html.Node) bool {
	for ; node != nil; node = node.NextSibling {
		if node.Type != html.TextNode || !safeStaticCSSValue(node.Data) {
			return false
		}
	}
	return true
}

func safeStaticCSSValue(value string) bool {
	lower := strings.ToLower(value)
	for _, forbidden := range []string{"@", "\\", "url", "image-set", "image(", "http:", "https:", "//", "expression", "behavior", "-moz-binding"} {
		if strings.Contains(lower, forbidden) {
			return false
		}
	}
	return true
}

func safeStaticAttribute(tag string, attr html.Attribute) bool {
	if attr.Namespace != "" || strings.HasPrefix(attr.Key, "on") {
		return false
	}
	switch attr.Key {
	case "class", "id", "title", "alt", "role", "dir", "lang", "width", "height", "colspan", "rowspan", "align", "scope":
		return true
	case "style":
		return safeStaticCSSValue(attr.Val)
	case "src":
		if tag != "img" {
			return false
		}
		lower := strings.ToLower(attr.Val)
		for _, prefix := range []string{"data:image/png;base64,", "data:image/jpeg;base64,", "data:image/gif;base64,", "data:image/webp;base64,"} {
			if strings.HasPrefix(lower, prefix) {
				return true
			}
		}
	}
	return strings.HasPrefix(attr.Key, "aria-")
}
