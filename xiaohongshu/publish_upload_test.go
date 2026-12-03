package xiaohongshu

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUploadImagesRequiresEveryFileBeforeUpload(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(first, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	err := uploadImages(nil, []string{first, filepath.Join(dir, "missing.png")})
	assert.ErrorContains(t, err, "第2张图片文件不可用")
}

func TestAcceptsImage(t *testing.T) {
	cases := []struct {
		name   string
		accept string
		want   bool
	}{
		{"图片扩展名", ".png,.webp", true},
		{"大写扩展名", ".JPG", true},
		{"MIME 通配", "image/*", true},
		{"非图片扩展名", ".xyz,.abc", false},
		{"非图片 MIME", "video/mp4", false},
		{"空值", "", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, acceptsImage(c.accept))
		})
	}
}
