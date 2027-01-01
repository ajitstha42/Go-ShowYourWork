package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/ajitstha42/go-showyourwork/internal/database"
	"github.com/ajitstha42/go-showyourwork/internal/storage"
)

const (
	maxImageBytes        = 5 << 20  // 5 MiB
	maxVideoBytes        = 50 << 20 // 50 MiB
	maxMediaPerProject   = 6
	maxUploadRequestSize = maxVideoBytes + (1 << 20) // file plus multipart overhead
	maxUploadMemory      = 4 << 20                   // multipart parts kept in memory; the rest spills to temp files
)

// allowedMedia maps the content types we accept to a file extension. The
// content type is sniffed from the file bytes, never trusted from the client.
var allowedMedia = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
	"video/mp4":  ".mp4",
	"video/webm": ".webm",
}

// uploadMediaPost handles the owner-only multipart upload of one media file
// for a project. The project page and the upload form live in project.tmpl.
// requireProjectOwner has already loaded the project and checked ownership.
func (app *application) uploadMediaPost(c *gin.Context) {
	project, ok := currentProject(c)
	if !ok {
		app.serverError(c, errors.New("upload media: project missing from context"))
		return
	}

	mediaList, err := app.queries.ListMediaByProject(c.Request.Context(), project.ID)
	if err != nil {
		app.serverError(c, err)
		return
	}

	// fail re-renders the project page with the upload error so the owner can
	// fix the problem without losing context.
	fail := func(status int, msg string) {
		app.render(c, status, "project.tmpl", templateData{
			Project:     &project,
			Media:       mediaList,
			UploadError: msg,
		})
	}

	if len(mediaList) >= maxMediaPerProject {
		fail(http.StatusUnprocessableEntity, fmt.Sprintf("A project can have at most %d media files.", maxMediaPerProject))
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadRequestSize)
	if err := c.Request.ParseMultipartForm(maxUploadMemory); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			fail(http.StatusRequestEntityTooLarge, "That file is too large.")
			return
		}
		fail(http.StatusUnprocessableEntity, "Choose an image or video to upload.")
		return
	}
	// The csrf middleware skips multipart parsing so the body was bounded
	// before being read; validate the hidden token now that the form is parsed.
	if !csrfTokenValid(c, c.Request.PostFormValue(csrfFieldName)) {
		c.String(http.StatusForbidden, "Invalid CSRF token.")
		return
	}
	fileHeader, err := c.FormFile("media")
	if err != nil {
		fail(http.StatusUnprocessableEntity, "Choose an image or video to upload.")
		return
	}
	if fileHeader.Size == 0 {
		fail(http.StatusUnprocessableEntity, "Choose an image or video to upload.")
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		app.serverError(c, err)
		return
	}
	defer file.Close()

	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		app.serverError(c, err)
		return
	}
	contentType := http.DetectContentType(head[:n])
	if parsed, _, err := mime.ParseMediaType(contentType); err == nil {
		contentType = parsed
	}
	ext, allowed := allowedMedia[contentType]
	if !allowed {
		fail(http.StatusUnprocessableEntity, "Only JPEG, PNG, GIF, WebP images and MP4, WebM videos are allowed.")
		return
	}

	kind := "image"
	limit := int64(maxImageBytes)
	if contentType == "video/mp4" || contentType == "video/webm" {
		kind = "video"
		limit = maxVideoBytes
	}
	if fileHeader.Size > limit {
		fail(http.StatusRequestEntityTooLarge, fmt.Sprintf("That file is too large. The maximum is %d MB.", limit>>20))
		return
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		app.serverError(c, err)
		return
	}

	key, err := newStorageKey(project.ID, ext)
	if err != nil {
		app.serverError(c, err)
		return
	}
	if err := app.media.Put(c.Request.Context(), key, contentType, file, fileHeader.Size); err != nil {
		app.serverError(c, err)
		return
	}

	_, err = app.queries.CreateMedia(c.Request.Context(), database.CreateMediaParams{
		ProjectID:   project.ID,
		Kind:        kind,
		StorageKey:  key,
		ContentType: contentType,
		SizeBytes:   fileHeader.Size,
	})
	if err != nil {
		// The object is already in the store; remove it so no orphan bytes
		// are left behind when the metadata insert fails.
		if delErr := app.media.Delete(c.Request.Context(), key); delErr != nil {
			log.Printf("web: cleanup media object %q: %v", key, delErr)
		}
		app.serverError(c, err)
		return
	}

	c.Redirect(http.StatusSeeOther, "/projects/"+strconv.FormatInt(project.ID, 10))
}

// deleteMediaPost removes one media item from a project. Only the project's
// owner may do so; the row is deleted first and the stored object is removed
// best-effort afterwards.
func (app *application) deleteMediaPost(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		app.serverError(c, errors.New("delete media: authenticated user missing from context"))
		return
	}

	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusNotFound, "Media not found.")
		return
	}
	media, err := app.queries.GetMedia(c.Request.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.String(http.StatusNotFound, "Media not found.")
		return
	}
	if err != nil {
		app.serverError(c, err)
		return
	}

	project, err := app.queries.GetProject(c.Request.Context(), media.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.String(http.StatusNotFound, "Media not found.")
		return
	}
	if err != nil {
		app.serverError(c, err)
		return
	}
	if project.UserID != user.ID {
		c.String(http.StatusForbidden, "Forbidden")
		return
	}

	if err := app.queries.DeleteMedia(c.Request.Context(), database.DeleteMediaParams{
		ID:        media.ID,
		ProjectID: media.ProjectID,
	}); err != nil {
		app.serverError(c, err)
		return
	}
	if err := app.media.Delete(c.Request.Context(), media.StorageKey); err != nil {
		log.Printf("web: delete media object %q: %v", media.StorageKey, err)
	}

	c.Redirect(http.StatusSeeOther, "/projects/"+strconv.FormatInt(media.ProjectID, 10))
}

// serveMedia streams a media object from the store through the app. The
// client's Range header is forwarded so video players can seek.
func (app *application) serveMedia(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusNotFound, "Media not found.")
		return
	}

	media, err := app.queries.GetMedia(c.Request.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.String(http.StatusNotFound, "Media not found.")
		return
	}
	if err != nil {
		app.serverError(c, err)
		return
	}

	obj, err := app.media.Get(c.Request.Context(), media.StorageKey, c.GetHeader("Range"))
	if storage.IsNotFound(err) {
		c.String(http.StatusNotFound, "Media not found.")
		return
	}
	if storage.IsInvalidRange(err) {
		c.String(http.StatusRequestedRangeNotSatisfiable, "Range not satisfiable.")
		return
	}
	if err != nil {
		app.serverError(c, err)
		return
	}
	defer obj.Body.Close()

	status := http.StatusOK
	headers := map[string]string{"Accept-Ranges": "bytes"}
	if obj.ContentRange != "" {
		status = http.StatusPartialContent
		headers["Content-Range"] = obj.ContentRange
	}
	c.DataFromReader(status, obj.ContentLength, media.ContentType, obj.Body, headers)
}

func newStorageKey(projectID int64, ext string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate storage key: %w", err)
	}
	return fmt.Sprintf("projects/%d/%s%s", projectID, hex.EncodeToString(b), ext), nil
}
