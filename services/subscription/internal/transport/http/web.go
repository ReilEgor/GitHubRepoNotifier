package http

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// pageFile is the file served on / (docs/spec/web.md); the other files are served under /static/.
const pageFile = "index.html"

// contentSecurityPolicy lets the page load only its own files: no inline script, no other origin, no framing.
const contentSecurityPolicy = "default-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// contentTypes are set explicitly: mime.TypeByExtension reads the OS database, which on some systems maps .js to
// text/plain, and with nosniff the browser then refuses to run the script.
var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".svg":  "image/svg+xml",
}

// webFile is one file of the page, read once at start.
type webFile struct {
	name        string
	contentType string
	etag        string
	body        []byte
}

// loadWebFiles reads every file of the top directory of files. The files are embedded in the binary, so reading them
// once costs nothing at run time, and the ETag is the hash of the content: it changes exactly when the file does.
func loadWebFiles(files fs.FS) (map[string]webFile, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("read web files: %w", err)
	}
	loaded := make(map[string]webFile, len(entries))
	for _, e := range entries {
		contentType, ok := contentTypes[path.Ext(e.Name())]
		if e.IsDir() || !ok {
			continue
		}
		body, err := fs.ReadFile(files, e.Name())
		if err != nil {
			return nil, fmt.Errorf("read web file %s: %w", e.Name(), err)
		}
		sum := sha256.Sum256(body)
		loaded[e.Name()] = webFile{
			name:        e.Name(),
			contentType: contentType,
			etag:        `"` + hex.EncodeToString(sum[:8]) + `"`,
			body:        body,
		}
	}
	if _, ok := loaded[pageFile]; !ok {
		return nil, fmt.Errorf("web files have no %s", pageFile)
	}
	return loaded, nil
}

// addWebRoutes serves the page on / and its files on /static/. The routes are outside /api/v1: the page holds no data,
// so it needs neither the API key nor the rate limit.
func addWebRoutes(r *gin.Engine, files fs.FS) error {
	loaded, err := loadWebFiles(files)
	if err != nil {
		return err
	}
	page := loaded[pageFile]
	servePage := func(c *gin.Context) { serveWebFile(c, page) }
	serveStatic := func(c *gin.Context) {
		// The keys have no slash, so a nested or relative path finds nothing.
		f, ok := loaded[strings.TrimPrefix(c.Param("filepath"), "/")]
		if !ok || f.name == pageFile {
			c.Status(http.StatusNotFound)
			return
		}
		serveWebFile(c, f)
	}
	r.GET("/", servePage)
	r.HEAD("/", servePage)
	r.GET("/static/*filepath", serveStatic)
	r.HEAD("/static/*filepath", serveStatic)
	return nil
}

// serveWebFile writes f with the headers of docs/spec/web.md. no-cache makes the browser ask every time, and the ETag
// turns the answer into an empty 304 while the file is unchanged.
func serveWebFile(c *gin.Context, f webFile) {
	h := c.Writer.Header()
	h.Set("Content-Type", f.contentType)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", f.etag)
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	http.ServeContent(c.Writer, c.Request, f.name, time.Time{}, bytes.NewReader(f.body))
}
