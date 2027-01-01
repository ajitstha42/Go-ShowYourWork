package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/ajitstha42/go-showyourwork/internal/database"
	"github.com/ajitstha42/go-showyourwork/internal/storage"
)

type fakePut struct {
	key         string
	contentType string
	body        []byte
	size        int64
}

type fakeMediaStore struct {
	objects   map[string][]byte
	puts      []fakePut
	deleted   []string
	putErr    error
	getErr    error
	deleteErr error
}

func (f *fakeMediaStore) Put(_ context.Context, key, contentType string, body io.Reader, size int64) error {
	if f.putErr != nil {
		return f.putErr
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if f.objects == nil {
		f.objects = make(map[string][]byte)
	}
	f.objects[key] = data
	f.puts = append(f.puts, fakePut{key: key, contentType: contentType, body: data, size: size})
	return nil
}

func (f *fakeMediaStore) Get(_ context.Context, key, rangeHeader string) (*storage.Object, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	data, ok := f.objects[key]
	if !ok {
		return nil, errors.New("object not found")
	}
	obj := &storage.Object{
		Body:          io.NopCloser(bytes.NewReader(data)),
		ContentLength: int64(len(data)),
	}
	if strings.HasPrefix(rangeHeader, "bytes=") {
		parts := strings.SplitN(strings.TrimPrefix(rangeHeader, "bytes="), "-", 2)
		start, _ := strconv.Atoi(parts[0])
		end := len(data) - 1
		if len(parts) == 2 && parts[1] != "" {
			end, _ = strconv.Atoi(parts[1])
		}
		obj.Body = io.NopCloser(bytes.NewReader(data[start : end+1]))
		obj.ContentLength = int64(end - start + 1)
		obj.ContentRange = fmt.Sprintf("bytes %d-%d/%d", start, end, len(data))
	}
	return obj, nil
}

func (f *fakeMediaStore) Delete(_ context.Context, key string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.objects, key)
	f.deleted = append(f.deleted, key)
	return nil
}

func testRouterWithMedia(t *testing.T, store dataStore, media mediaStore) *gin.Engine {
	t.Helper()
	app := testApplication(t, store)
	app.media = media
	return app.routes()
}

func postMultipartWithCookie(t *testing.T, router http.Handler, path, field, filename string, content []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	if err := mw.WriteField(csrfFieldName, testCSRFToken); err != nil {
		t.Fatalf("write csrf field: %v", err)
	}
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatalf("write multipart file: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cookie != nil {
		req.AddCookie(cookie)
	}
	req.AddCookie(csrfCookie())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// pngBytes starts with the PNG signature so http.DetectContentType sniffs it
// as image/png.
func pngBytes(extra int) []byte {
	b := []byte("\x89PNG\r\n\x1a\n")
	return append(b, bytes.Repeat([]byte{0}, extra)...)
}

// mp4Bytes has an ftyp box at offset 4 so http.DetectContentType sniffs it as
// video/mp4.
func mp4Bytes() []byte {
	return []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")
}

func seedOwnedProject(store *fakeStore, projectID, ownerID int64) {
	store.seedProject(database.GetProjectRow{
		ID:         projectID,
		UserID:     ownerID,
		Title:      "Portfolio site",
		AuthorName: "Ada Lovelace",
	})
}

func TestUploadMediaRequiresOwnerRecruitee(t *testing.T) {
	t.Run("anonymous redirected to login", func(t *testing.T) {
		store := &fakeStore{}
		seedOwnedProject(store, 5, 1)
		media := &fakeMediaStore{}
		router := testRouterWithMedia(t, store, media)

		rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "pic.png", pngBytes(0), nil)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
		if len(media.puts) != 0 {
			t.Errorf("media puts = %d, want 0", len(media.puts))
		}
	})

	t.Run("recruiter forbidden", func(t *testing.T) {
		store := &fakeStore{}
		seedOwnedProject(store, 5, 1)
		media := &fakeMediaStore{}
		router := testRouterWithMedia(t, store, media)

		rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "pic.png", pngBytes(0), recruiterSession(t, store))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
		if len(media.puts) != 0 {
			t.Errorf("media puts = %d, want 0", len(media.puts))
		}
	})

	t.Run("non-owner recruitee forbidden", func(t *testing.T) {
		store := &fakeStore{}
		seedOwnedProject(store, 5, 1)
		media := &fakeMediaStore{}
		router := testRouterWithMedia(t, store, media)

		rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "pic.png", pngBytes(0), recruiteeSession(t, store, 2))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
		if len(media.puts) != 0 {
			t.Errorf("media puts = %d, want 0", len(media.puts))
		}
	})

	t.Run("unknown project not found", func(t *testing.T) {
		store := &fakeStore{}
		media := &fakeMediaStore{}
		router := testRouterWithMedia(t, store, media)

		rec := postMultipartWithCookie(t, router, "/projects/999/media", "media", "pic.png", pngBytes(0), recruiteeSession(t, store, 1))

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
		}
	})
}

func TestUploadMediaValidImage(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	media := &fakeMediaStore{}
	router := testRouterWithMedia(t, store, media)
	content := pngBytes(100)

	rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "pic.png", content, recruiteeSession(t, store, 42))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/projects/5" {
		t.Errorf("Location = %q, want /projects/5", loc)
	}
	if len(media.puts) != 1 {
		t.Fatalf("media puts = %d, want 1", len(media.puts))
	}
	put := media.puts[0]
	if !strings.HasPrefix(put.key, "projects/5/") || !strings.HasSuffix(put.key, ".png") {
		t.Errorf("storage key = %q, want projects/5/<random>.png", put.key)
	}
	if put.contentType != "image/png" {
		t.Errorf("content type = %q, want image/png", put.contentType)
	}
	if put.size != int64(len(content)) {
		t.Errorf("size = %d, want %d", put.size, len(content))
	}
	if !bytes.Equal(put.body, content) {
		t.Error("stored object body does not match uploaded bytes")
	}

	if len(store.createdMedia) != 1 {
		t.Fatalf("CreateMedia calls = %d, want 1", len(store.createdMedia))
	}
	arg := store.createdMedia[0]
	if arg.ProjectID != 5 {
		t.Errorf("ProjectID = %d, want 5", arg.ProjectID)
	}
	if arg.Kind != "image" {
		t.Errorf("Kind = %q, want image", arg.Kind)
	}
	if arg.StorageKey != put.key {
		t.Errorf("StorageKey = %q, want %q", arg.StorageKey, put.key)
	}
	if arg.ContentType != "image/png" {
		t.Errorf("ContentType = %q, want image/png", arg.ContentType)
	}
	if arg.SizeBytes != int64(len(content)) {
		t.Errorf("SizeBytes = %d, want %d", arg.SizeBytes, len(content))
	}
}

func TestUploadMediaValidVideo(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	media := &fakeMediaStore{}
	router := testRouterWithMedia(t, store, media)

	rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "clip.mp4", mp4Bytes(), recruiteeSession(t, store, 42))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if len(media.puts) != 1 {
		t.Fatalf("media puts = %d, want 1", len(media.puts))
	}
	if media.puts[0].contentType != "video/mp4" {
		t.Errorf("content type = %q, want video/mp4", media.puts[0].contentType)
	}
	if len(store.createdMedia) != 1 || store.createdMedia[0].Kind != "video" {
		t.Errorf("CreateMedia = %+v, want kind video", store.createdMedia)
	}
}

func TestUploadMediaRejectsUnsupportedType(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	media := &fakeMediaStore{}
	router := testRouterWithMedia(t, store, media)

	rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "notes.txt", []byte("just some text"), recruiteeSession(t, store, 42))

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
	if !strings.Contains(rec.Body.String(), "Only JPEG, PNG, GIF, WebP images and MP4, WebM videos are allowed.") {
		t.Error("response missing allowed-types message")
	}
	if len(media.puts) != 0 {
		t.Errorf("media puts = %d, want 0", len(media.puts))
	}
	if len(store.createdMedia) != 0 {
		t.Errorf("CreateMedia calls = %d, want 0", len(store.createdMedia))
	}
}

func TestUploadMediaRejectsOversizedImage(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	media := &fakeMediaStore{}
	router := testRouterWithMedia(t, store, media)

	rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "huge.png", pngBytes(maxImageBytes), recruiteeSession(t, store, 42))

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
	if !strings.Contains(rec.Body.String(), "That file is too large. The maximum is 5 MB.") {
		t.Error("response missing size-limit message")
	}
	if len(media.puts) != 0 {
		t.Errorf("media puts = %d, want 0", len(media.puts))
	}
}

func TestUploadMediaRejectsMissingFile(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	media := &fakeMediaStore{}
	router := testRouterWithMedia(t, store, media)

	rec := postMultipartWithCookie(t, router, "/projects/5/media", "other", "pic.png", pngBytes(0), recruiteeSession(t, store, 42))

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
	if !strings.Contains(rec.Body.String(), "Choose an image or video to upload.") {
		t.Error("response missing missing-file message")
	}
}

func TestUploadMediaLimitPerProject(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	for i := int64(1); i <= maxMediaPerProject; i++ {
		store.seedMedia(database.Medium{
			ID: i, ProjectID: 5, Kind: "image", StorageKey: fmt.Sprintf("key-%d", i),
			ContentType: "image/png", Position: int32(i),
		})
	}
	media := &fakeMediaStore{}
	router := testRouterWithMedia(t, store, media)

	rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "pic.png", pngBytes(0), recruiteeSession(t, store, 42))

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
	if !strings.Contains(rec.Body.String(), "A project can have at most 6 media files.") {
		t.Error("response missing max-media message")
	}
	if len(media.puts) != 0 {
		t.Errorf("media puts = %d, want 0", len(media.puts))
	}
}

func TestUploadMediaStoreError(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	media := &fakeMediaStore{putErr: errors.New("s3 down")}
	router := testRouterWithMedia(t, store, media)

	rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "pic.png", pngBytes(0), recruiteeSession(t, store, 42))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "s3 down") {
		t.Error("response leaked internal error")
	}
	if len(store.createdMedia) != 0 {
		t.Errorf("CreateMedia calls = %d, want 0", len(store.createdMedia))
	}
}

func TestUploadMediaCleansUpObjectWhenInsertFails(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	store.createMediaErr = errors.New("insert failed")
	media := &fakeMediaStore{}
	router := testRouterWithMedia(t, store, media)

	rec := postMultipartWithCookie(t, router, "/projects/5/media", "media", "pic.png", pngBytes(0), recruiteeSession(t, store, 42))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if len(media.puts) != 1 {
		t.Fatalf("media puts = %d, want 1", len(media.puts))
	}
	if len(media.deleted) != 1 || media.deleted[0] != media.puts[0].key {
		t.Errorf("deleted = %v, want uploaded key %q", media.deleted, media.puts[0].key)
	}
	if _, exists := media.objects[media.puts[0].key]; exists {
		t.Error("orphan object left in store")
	}
}

func TestViewProjectShowsMediaAndOwnerUploadForm(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "k7", ContentType: "image/png", Position: 0})
	store.seedMedia(database.Medium{ID: 8, ProjectID: 5, Kind: "video", StorageKey: "k8", ContentType: "video/mp4", Position: 1})
	router := testRouter(t, store)

	t.Run("public sees media but no owner controls", func(t *testing.T) {
		rec := getWithCookie(router, "/projects/5", nil)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		for _, want := range []string{`src="/media/7"`, `src="/media/8"`, `<video`, `controls`} {
			if !strings.Contains(body, want) {
				t.Errorf("project page missing %q", want)
			}
		}
		for _, button := range []string{
			`action="/projects/5/media"`,
			`href="/projects/5/edit"`,
			`action="/projects/5/delete"`,
			`action="/media/7/delete"`,
		} {
			if strings.Contains(body, button) {
				t.Errorf("anonymous project page shows %q", button)
			}
		}
	})

	t.Run("owner sees upload form and edit/delete controls", func(t *testing.T) {
		rec := getWithCookie(router, "/projects/5", recruiteeSession(t, store, 42))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		for _, want := range []string{
			`action="/projects/5/media"`,
			`enctype="multipart/form-data"`,
			`name="media"`,
			`href="/projects/5/edit"`,
			`action="/projects/5/delete"`,
			`action="/media/7/delete"`,
			`action="/media/8/delete"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("owner project page missing %q", want)
			}
		}
	})

	t.Run("non-owner recruitee sees no owner controls", func(t *testing.T) {
		rec := getWithCookie(router, "/projects/5", recruiteeSession(t, store, 2))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		for _, button := range []string{
			`action="/projects/5/media"`,
			`href="/projects/5/edit"`,
			`action="/projects/5/delete"`,
			`action="/media/7/delete"`,
		} {
			if strings.Contains(body, button) {
				t.Errorf("non-owner project page shows %q", button)
			}
		}
	})
}

func TestDeleteMedia(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "projects/5/a.png"})
	media := &fakeMediaStore{objects: map[string][]byte{"projects/5/a.png": []byte("a")}}
	router := testRouterWithMedia(t, store, media)

	rec := postFormWithCookie(router, "/media/7/delete", url.Values{}, recruiteeSession(t, store, 42))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/projects/5" {
		t.Errorf("Location = %q, want /projects/5", loc)
	}
	if len(store.deletedMedia) != 1 || store.deletedMedia[0].ID != 7 || store.deletedMedia[0].ProjectID != 5 {
		t.Errorf("DeleteMedia calls = %+v, want ID 7 project 5", store.deletedMedia)
	}
	if len(media.deleted) != 1 || media.deleted[0] != "projects/5/a.png" {
		t.Errorf("deleted objects = %v, want projects/5/a.png", media.deleted)
	}
	if len(media.objects) != 0 {
		t.Errorf("object left in store: %v", media.objects)
	}
}

func TestDeleteMediaAccessAndErrors(t *testing.T) {
	t.Run("non-owner recruitee forbidden", func(t *testing.T) {
		store := &fakeStore{}
		seedOwnedProject(store, 5, 42)
		store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "k7"})
		media := &fakeMediaStore{objects: map[string][]byte{"k7": []byte("a")}}
		router := testRouterWithMedia(t, store, media)

		rec := postFormWithCookie(router, "/media/7/delete", url.Values{}, recruiteeSession(t, store, 2))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
		if len(store.deletedMedia) != 0 || len(media.deleted) != 0 {
			t.Error("non-owner delete changed data")
		}
	})

	t.Run("recruiter forbidden", func(t *testing.T) {
		store := &fakeStore{}
		seedOwnedProject(store, 5, 42)
		store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "k7"})
		media := &fakeMediaStore{}
		router := testRouterWithMedia(t, store, media)

		rec := postFormWithCookie(router, "/media/7/delete", url.Values{}, recruiterSession(t, store))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("anonymous redirected", func(t *testing.T) {
		store := &fakeStore{}
		seedOwnedProject(store, 5, 42)
		store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "k7"})
		router := testRouterWithMedia(t, store, &fakeMediaStore{})

		rec := postForm(router, "/media/7/delete", url.Values{})

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("Location = %q, want /login", loc)
		}
	})

	t.Run("unknown media not found", func(t *testing.T) {
		store := &fakeStore{}
		router := testRouterWithMedia(t, store, &fakeMediaStore{})

		for _, path := range []string{"/media/999/delete", "/media/not-a-number/delete"} {
			rec := postFormWithCookie(router, path, url.Values{}, recruiteeSession(t, store, 42))
			if rec.Code != http.StatusNotFound {
				t.Errorf("POST %s status = %d, want %d", path, rec.Code, http.StatusNotFound)
			}
		}
	})

	t.Run("media without project not found", func(t *testing.T) {
		store := &fakeStore{}
		store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "k7"})
		router := testRouterWithMedia(t, store, &fakeMediaStore{})

		rec := postFormWithCookie(router, "/media/7/delete", url.Values{}, recruiteeSession(t, store, 42))

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
		}
	})

	t.Run("storage delete failure still completes", func(t *testing.T) {
		store := &fakeStore{}
		seedOwnedProject(store, 5, 42)
		store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "k7"})
		media := &fakeMediaStore{deleteErr: errors.New("s3 down")}
		router := testRouterWithMedia(t, store, media)

		rec := postFormWithCookie(router, "/media/7/delete", url.Values{}, recruiteeSession(t, store, 42))

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
		}
		if len(store.deletedMedia) != 1 {
			t.Errorf("DeleteMedia calls = %d, want 1", len(store.deletedMedia))
		}
	})

	t.Run("database error keeps object", func(t *testing.T) {
		store := &fakeStore{deleteMediaErr: errors.New("db exploded")}
		seedOwnedProject(store, 5, 42)
		store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "k7"})
		media := &fakeMediaStore{objects: map[string][]byte{"k7": []byte("a")}}
		router := testRouterWithMedia(t, store, media)

		rec := postFormWithCookie(router, "/media/7/delete", url.Values{}, recruiteeSession(t, store, 42))

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if len(media.deleted) != 0 {
			t.Errorf("object deleted despite failed DB delete: %v", media.deleted)
		}
	})
}

func TestServeMedia(t *testing.T) {
	store := &fakeStore{}
	seedOwnedProject(store, 5, 42)
	store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "projects/5/abc.png", ContentType: "image/png", SizeBytes: 12})
	media := &fakeMediaStore{objects: map[string][]byte{"projects/5/abc.png": pngBytes(4)}}
	router := testRouterWithMedia(t, store, media)

	rec := getWithCookie(router, "/media/7", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", ct)
	}
	if ar := rec.Header().Get("Accept-Ranges"); ar != "bytes" {
		t.Errorf("Accept-Ranges = %q, want bytes", ar)
	}
	if !bytes.Equal(rec.Body.Bytes(), media.objects["projects/5/abc.png"]) {
		t.Error("response body does not match stored object")
	}
}

func TestServeMediaRange(t *testing.T) {
	store := &fakeStore{}
	store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "video", StorageKey: "projects/5/abc.mp4", ContentType: "video/mp4", SizeBytes: 12})
	media := &fakeMediaStore{objects: map[string][]byte{"projects/5/abc.mp4": []byte("0123456789ab")}}
	router := testRouterWithMedia(t, store, media)

	req := httptest.NewRequest(http.MethodGet, "/media/7", nil)
	req.Header.Set("Range", "bytes=0-3")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusPartialContent)
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes 0-3/12" {
		t.Errorf("Content-Range = %q, want bytes 0-3/12", cr)
	}
	if body := rec.Body.String(); body != "0123" {
		t.Errorf("body = %q, want 0123", body)
	}
}

func TestServeMediaNotFound(t *testing.T) {
	store := &fakeStore{}
	router := testRouterWithMedia(t, store, &fakeMediaStore{})

	for _, path := range []string{"/media/999", "/media/not-a-number"} {
		rec := getWithCookie(router, path, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want %d", path, rec.Code, http.StatusNotFound)
		}
	}
}

func TestServeMediaStoreError(t *testing.T) {
	store := &fakeStore{}
	store.seedMedia(database.Medium{ID: 7, ProjectID: 5, Kind: "image", StorageKey: "k", ContentType: "image/png"})
	router := testRouterWithMedia(t, store, &fakeMediaStore{getErr: errors.New("s3 down")})

	rec := getWithCookie(router, "/media/7", nil)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "s3 down") {
		t.Error("response leaked internal error")
	}
}
