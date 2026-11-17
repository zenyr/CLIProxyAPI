package openai

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAudioTranscriptionsRejectsInvalidUploads(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name   string
		files  int
		size   int
		status int
	}{
		{name: "missing file", status: 400},
		{name: "empty file", files: 1, status: 400},
		{name: "duplicate file", files: 2, size: 1, status: 400},
		{name: "file limit", files: 1, size: maxTranscriptionFile + 1, status: 413},
		{name: "body limit", files: 1, size: maxTranscriptionBody + 1, status: 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for i := 0; i < tc.files; i++ {
				part, err := writer.CreateFormFile("file", "test.wav")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := part.Write(make([]byte, tc.size)); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			router := gin.New()
			router.POST("/v1/audio/transcriptions", (&OpenAIAPIHandler{}).AudioTranscriptions)
			req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			resp := httptest.NewRecorder()
			router.ServeHTTP(resp, req)
			if resp.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", resp.Code, tc.status, resp.Body.String())
			}
		})
	}
	t.Run("non multipart", func(t *testing.T) {
		router := gin.New()
		router.POST("/v1/audio/transcriptions", (&OpenAIAPIHandler{}).AudioTranscriptions)
		req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewBufferString(`{}`))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		if resp.Code != http.StatusBadRequest {
			t.Fatalf("status=%d", resp.Code)
		}
	})
}
