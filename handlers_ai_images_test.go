package main

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func workbenchTestRouter() *gin.Engine {
	r := gin.New()
	s := &AppServer{}
	r.POST("/ai/models", s.aiModelsHandler)
	r.GET("/api/v1/images/:id", s.getImageHandler)
	return r
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func isolateImageStorage(t *testing.T) {
	t.Helper()
	isolateDataRoot(t)
}

func TestStoredImageRequiresAuthentication(t *testing.T) {
	isolateImageStorage(t)
	r := setupRoutes(NewAppServer(NewXiaohongshuService(), "service-token"))
	data := testPNG(t)
	img, err := saveWorkbenchImage(data, "配图")
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(img.Path) || !workbenchImageID.MatchString(img.ID) {
		t.Fatalf("invalid publish path: %+v", img)
	}
	stat, err := os.Stat(img.Path)
	if err != nil || stat.Mode().Perm() != 0600 {
		t.Fatalf("invalid file permissions: %v", err)
	}
	stored, err := os.ReadFile(img.Path)
	if err != nil || !bytes.Equal(stored, data) {
		t.Fatal("publish input bytes changed")
	}
	unauthenticated := httptest.NewRecorder()
	r.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, img.URL, nil))
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatal("image accessible without service token")
	}
	get := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, img.URL, nil)
	req.Header.Set("Authorization", "Bearer service-token")
	r.ServeHTTP(get, req)
	if get.Code != http.StatusOK || !bytes.Equal(get.Body.Bytes(), data) || get.Header().Get("Content-Type") != "image/png" || get.Header().Get("X-Content-Type-Options") != "nosniff" || get.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("invalid image response: %d %v", get.Code, get.Header())
	}
}

func TestImageFetchRejectsTraversalAndEscapingSymlink(t *testing.T) {
	isolateImageStorage(t)
	s := &AppServer{}
	for _, id := range []string{"../secret", "%2e%2e%2fsecret", "file.png", strings.Repeat("a", 32) + ".svg", ""} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Params = gin.Params{{Key: "id", Value: id}}
		s.getImageHandler(c)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("accepted id %q", id)
		}
	}
	dir, _ := imageStorageDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(outside, []byte("private bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("b", 32) + ".png"
	if err := os.Symlink(outside, filepath.Join(dir, id)); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	workbenchTestRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/images/"+id, nil))
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "private bytes") {
		t.Fatal("symlink escaped image storage")
	}
}

func TestAIRequestRejectsOversizeAndTrailingJSON(t *testing.T) {
	for _, body := range []string{`{} {}`, `{"topic":"` + strings.Repeat("x", maxAIRequestBytes) + `"}`} {
		rec := httptest.NewRecorder()
		workbenchTestRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ai/models", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatal("accepted invalid request")
		}
		if bytes.Contains(rec.Body.Bytes(), []byte(strings.Repeat("x", 100))) {
			t.Fatal("reflected request body")
		}
	}
}

func TestGeneratedImageDownloadLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.CopyN(w, strings.NewReader(strings.Repeat("x", maxImageBytes+1)), maxImageBytes+1)
	}))
	defer server.Close()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if _, err := newLLMClient().downloadImage(req.Context(), server.URL, LLMConfig{}, ""); err == nil || !strings.Contains(err.Error(), "10MiB") {
		t.Fatalf("download limit missing: %v", err)
	}
}
