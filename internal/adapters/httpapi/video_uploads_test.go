package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/httpapi"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type videoUploadResponse struct {
	ID             string `json:"id"`
	SizeBytes      int64  `json:"size_bytes"`
	ReceivedBytes  int64  `json:"received_bytes"`
	ChunkSizeBytes int64  `json:"chunk_size_bytes"`
	Complete       bool   `json:"complete"`
}

func startVideoUpload(t *testing.T, ts *httptest.Server, token string, size int64) videoUploadResponse {
	t.Helper()
	body := fmt.Sprintf(`{"filename":"БОГ ЕСТЬ.mp4","size_bytes":%d}`, size)
	resp := doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads", token, strings.NewReader(body))
	if resp.StatusCode != http.StatusCreated {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("start status = %d, want 201: %s", resp.StatusCode, data)
	}
	var upload videoUploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}
	return upload
}

func sendVideoChunk(t *testing.T, ts *httptest.Server, token, id string, offset int64, data []byte) *http.Response {
	t.Helper()
	url := fmt.Sprintf("%s/api/v1/video-uploads/%s?offset=%d", ts.URL, id, offset)
	return doAuthed(t, http.MethodPatch, url, token, bytes.NewReader(data))
}

func decodeVideoUpload(t *testing.T, resp *http.Response) videoUploadResponse {
	t.Helper()
	var upload videoUploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}
	return upload
}

// The web app used to send the whole video as one multipart request. The
// Next.js /api/v1 rewrite forwards only the first 10 MB of a body, so large
// uploads failed and left the backend waiting. Chunks keep every request
// small and can be retried individually.
func TestVideoUploadChunkedLifecycle(t *testing.T) {
	ts, repo, jobs, token := newVideoStudioHTTPServer(t, true)
	chunk := application.VideoUploadChunkBytes
	content := make([]byte, 2*chunk+123)
	for i := range content {
		content[i] = byte(i % 251)
	}

	upload := startVideoUpload(t, ts, token, int64(len(content)))
	if upload.ReceivedBytes != 0 || upload.ChunkSizeBytes != chunk {
		t.Fatalf("unexpected new upload: %+v", upload)
	}

	for offset := int64(0); offset < int64(len(content)); offset += chunk {
		end := min(offset+chunk, int64(len(content)))
		resp := sendVideoChunk(t, ts, token, upload.ID, offset, content[offset:end])
		if resp.StatusCode != http.StatusOK {
			data, _ := io.ReadAll(resp.Body)
			t.Fatalf("chunk at %d status = %d: %s", offset, resp.StatusCode, data)
		}
		if got := decodeVideoUpload(t, resp).ReceivedBytes; got != end {
			t.Fatalf("received after chunk at %d = %d, want %d", offset, got, end)
		}
		if offset == 0 {
			// A retry after a lost response re-sends the same chunk.
			resp = sendVideoChunk(t, ts, token, upload.ID, 0, content[:end])
			if resp.StatusCode != http.StatusOK || decodeVideoUpload(t, resp).ReceivedBytes != end {
				t.Fatalf("retrying the first chunk must be idempotent, status = %d", resp.StatusCode)
			}
		}
	}

	resp := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-uploads/"+upload.ID, token, nil)
	if got := decodeVideoUpload(t, resp); !got.Complete || got.ReceivedBytes != int64(len(content)) {
		t.Fatalf("upload not complete: %+v", got)
	}

	resp = doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads/"+upload.ID+"/complete", token, nil)
	if resp.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("complete status = %d, want 202: %s", resp.StatusCode, data)
	}
	var payload struct {
		Project struct {
			ID     int64  `json:"id"`
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"project"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Project.Title != "БОГ ЕСТЬ" || payload.Project.Status != string(domain.VideoProjectStatusQueued) {
		t.Fatalf("unexpected project: %+v", payload.Project)
	}
	if len(jobs.enqueued) != 1 || jobs.enqueued[0] != payload.Project.ID {
		t.Fatalf("expected enqueue for project %d, got %v", payload.Project.ID, jobs.enqueued)
	}
	stored, err := os.ReadFile(repo.projects[payload.Project.ID].SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, content) {
		t.Fatal("stored source does not match the uploaded bytes")
	}

	resp = doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-uploads/"+upload.ID, token, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("completed upload status = %d, want 404", resp.StatusCode)
	}
}

func TestVideoUploadRejectsGapsOversizedChunksAndEarlyCompletion(t *testing.T) {
	ts, _, _, token := newVideoStudioHTTPServer(t, true)
	upload := startVideoUpload(t, ts, token, 100)

	if resp := sendVideoChunk(t, ts, token, upload.ID, 50, make([]byte, 10)); resp.StatusCode != http.StatusConflict {
		t.Fatalf("gap status = %d, want 409", resp.StatusCode)
	}
	if resp := sendVideoChunk(t, ts, token, upload.ID, 0, make([]byte, 101)); resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunk past the declared size status = %d, want 413", resp.StatusCode)
	}
	resp := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-uploads/"+upload.ID, token, nil)
	if got := decodeVideoUpload(t, resp).ReceivedBytes; got != 0 {
		t.Fatalf("rejected chunk left %d bytes behind", got)
	}
	resp = doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads/"+upload.ID+"/complete", token, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("early complete status = %d, want 409", resp.StatusCode)
	}

	big := startVideoUpload(t, ts, token, 3*application.VideoUploadChunkBytes)
	resp = sendVideoChunk(t, ts, token, big.ID, 0, make([]byte, application.VideoUploadChunkBytes+1))
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized chunk status = %d, want 413", resp.StatusCode)
	}
}

func TestVideoUploadRejectsUpFront(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServerWith(t, func(v *application.VideoStudio) {
		v.MaxUploadBytes = 1 << 20
	})

	resp := doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads", token,
		strings.NewReader(fmt.Sprintf(`{"filename":"big.mp4","size_bytes":%d}`, 2<<20)))
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("too large status = %d, want 413", resp.StatusCode)
	}
	resp = doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads", token,
		strings.NewReader(`{"filename":"empty.mp4","size_bytes":0}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty status = %d, want 400", resp.StatusCode)
	}

	for i := 0; i < application.MaxActiveProjectsPerUser; i++ {
		if err := repo.Create(context.Background(), &domain.VideoProject{UserID: 1, Status: domain.VideoProjectStatusQueued}); err != nil {
			t.Fatal(err)
		}
	}
	resp = doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads", token,
		strings.NewReader(`{"filename":"clip.mp4","size_bytes":10}`))
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("queue full status = %d, want 429", resp.StatusCode)
	}
}

// When the queue fills up while the bytes are in flight, completing must
// fail with 429 but keep the upload so it can be completed later.
func TestVideoUploadCompleteKeepsUploadWhenQueueFull(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	upload := startVideoUpload(t, ts, token, 5)
	if resp := sendVideoChunk(t, ts, token, upload.ID, 0, []byte("bytes")); resp.StatusCode != http.StatusOK {
		t.Fatalf("chunk status = %d", resp.StatusCode)
	}
	for i := 0; i < application.MaxActiveProjectsPerUser; i++ {
		if err := repo.Create(context.Background(), &domain.VideoProject{UserID: 1, Status: domain.VideoProjectStatusQueued}); err != nil {
			t.Fatal(err)
		}
	}
	resp := doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads/"+upload.ID+"/complete", token, nil)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("complete status = %d, want 429", resp.StatusCode)
	}
	resp = doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-uploads/"+upload.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !decodeVideoUpload(t, resp).Complete {
		t.Fatal("upload must survive a 429 on complete")
	}
}

func TestVideoUploadIsPrivateToItsOwner(t *testing.T) {
	ts, _, _, token := newVideoStudioHTTPServer(t, true)
	upload := startVideoUpload(t, ts, token, 5)
	other, _, err := auth.NewTokenIssuer("test-secret").Issue(2, 777)
	if err != nil {
		t.Fatal(err)
	}

	base := ts.URL + "/api/v1/video-uploads/" + upload.ID
	if resp := doAuthed(t, http.MethodGet, base, other, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user get = %d, want 404", resp.StatusCode)
	}
	if resp := sendVideoChunk(t, ts, other, upload.ID, 0, []byte("bytes")); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user chunk = %d, want 404", resp.StatusCode)
	}
	if resp := doAuthed(t, http.MethodPost, base+"/complete", other, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user complete = %d, want 404", resp.StatusCode)
	}
	if resp := doAuthed(t, http.MethodDelete, base, other, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user delete = %d, want 404", resp.StatusCode)
	}

	if resp := doAuthed(t, http.MethodDelete, base, token, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("owner delete = %d, want 204", resp.StatusCode)
	}
	if resp := doAuthed(t, http.MethodGet, base, token, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("get after delete = %d, want 404", resp.StatusCode)
	}
}

// sendStalledRequest writes the headers and only part of the declared body,
// then waits for the server's answer without closing the connection.
func sendStalledRequest(t *testing.T, ts *httptest.Server, method, path, token, contentType string, contentLength int, partial []byte) *http.Response {
	t.Helper()
	conn, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	head := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: test\r\nAuthorization: Bearer %s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n",
		method, path, token, contentType, contentLength)
	if _, err := conn.Write(append([]byte(head), partial...)); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("no response to a stalled upload (the request hangs): %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// A body cut short upstream (the original bug: the proxy forwarded 10 MB of a
// larger request but kept the full Content-Length) must not hold the request
// open forever.
func TestVideoUploadChunkStallTimesOut(t *testing.T) {
	t.Cleanup(httpapi.SetUploadIdleTimeoutForTest(200 * time.Millisecond))
	ts, _, _, token := newVideoStudioHTTPServer(t, true)
	upload := startVideoUpload(t, ts, token, 100)

	resp := sendStalledRequest(t, ts, http.MethodPatch, "/api/v1/video-uploads/"+upload.ID+"?offset=0", token,
		"application/octet-stream", 100, make([]byte, 10))
	if resp.StatusCode != http.StatusRequestTimeout {
		t.Fatalf("stalled chunk status = %d, want 408", resp.StatusCode)
	}
	got := doAuthed(t, http.MethodGet, ts.URL+"/api/v1/video-uploads/"+upload.ID, token, nil)
	if received := decodeVideoUpload(t, got).ReceivedBytes; received != 0 {
		t.Fatalf("stalled chunk left %d bytes behind", received)
	}
}

func TestCreateVideoProjectStallTimesOut(t *testing.T) {
	t.Cleanup(httpapi.SetUploadIdleTimeoutForTest(200 * time.Millisecond))
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)
	body, contentType := multipartVideo(t, "clip.mp4", bytes.Repeat([]byte("v"), 4096))

	resp := sendStalledRequest(t, ts, http.MethodPost, "/api/v1/video-projects", token,
		contentType, body.Len(), body.Bytes()[:1024])
	if resp.StatusCode != http.StatusRequestTimeout {
		t.Fatalf("stalled upload status = %d, want 408", resp.StatusCode)
	}
	if len(repo.projects) != 0 {
		t.Fatal("a stalled upload must not create a project")
	}
}

func TestCreateVideoProjectRejectsOversizedContentLength(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServerWith(t, func(v *application.VideoStudio) {
		v.MaxUploadBytes = 1024
	})
	// Only the headers are sent: the 413 must come from Content-Length alone,
	// not after the whole oversized body has been read.
	resp := sendStalledRequest(t, ts, http.MethodPost, "/api/v1/video-projects", token,
		"multipart/form-data; boundary=x", 4<<20, nil)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", resp.StatusCode)
	}
	if len(repo.projects) != 0 {
		t.Fatal("an oversized upload must not create a project")
	}
}

func TestVideoUploadCarriesShortsOptions(t *testing.T) {
	ts, repo, _, token := newVideoStudioHTTPServer(t, true)

	resp := doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads", token,
		strings.NewReader(`{"filename":"fight.mp4","size_bytes":5,"shorts_length":"10m"}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown shorts_length status = %d, want 400", resp.StatusCode)
	}

	resp = doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads", token,
		strings.NewReader(`{"filename":"fight.mp4","size_bytes":5,"shorts_length":"1m_2m","shorts_count":2}`))
	if resp.StatusCode != http.StatusCreated {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("start status = %d, want 201: %s", resp.StatusCode, data)
	}
	var upload struct {
		ID            string `json:"id"`
		ShortsOptions struct {
			Length string `json:"length"`
			Count  int    `json:"count"`
		} `json:"shorts_options"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}
	if upload.ShortsOptions.Length != "1m_2m" || upload.ShortsOptions.Count != 2 {
		t.Fatalf("upload shorts_options = %+v", upload.ShortsOptions)
	}
	if resp := sendVideoChunk(t, ts, token, upload.ID, 0, []byte("12345")); resp.StatusCode != http.StatusOK {
		t.Fatalf("chunk status = %d", resp.StatusCode)
	}
	resp = doAuthed(t, http.MethodPost, ts.URL+"/api/v1/video-uploads/"+upload.ID+"/complete", token, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("complete status = %d, want 202", resp.StatusCode)
	}
	want := domain.VideoShortsOptions{Length: domain.ShortsLength1mTo2m, Count: 2}
	for _, project := range repo.projects {
		if project.ShortsOptions != want {
			t.Fatalf("project shorts options = %+v, want %+v", project.ShortsOptions, want)
		}
	}
}
