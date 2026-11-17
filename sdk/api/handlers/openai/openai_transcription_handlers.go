package openai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor/helps"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers"
)

const maxTranscriptionBody = 26 << 20
const maxTranscriptionFile = 25 << 20

// AudioTranscriptions accepts file uploads for xAI speech recognition.
func (h *OpenAIAPIHandler) AudioTranscriptions(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxTranscriptionBody)
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		status := http.StatusBadRequest
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			status = http.StatusRequestEntityTooLarge
		}
		writeSpeechError(c, status, "expected multipart/form-data with an audio file (maximum 25 MiB)")
		return
	}
	defer func() {
		if err := c.Request.MultipartForm.RemoveAll(); err != nil {
			c.Error(err)
		}
	}()
	form := c.Request.MultipartForm
	model := strings.TrimSpace(url.Values(form.Value).Get("model"))
	if model == "" {
		model = helps.XAITranscriptionModel
	}
	if speechModelBase(model) != helps.XAITranscriptionModel {
		writeSpeechError(c, http.StatusBadRequest, "model must be "+helps.XAITranscriptionModel)
		return
	}
	if format := url.Values(form.Value).Get("response_format"); format != "" && format != "json" {
		writeSpeechError(c, http.StatusBadRequest, "response_format must be json")
		return
	}
	doc := ojson.NewDocString(`{}`)
	for key, values := range form.Value {
		switch key {
		case "model", "response_format":
			continue
		case "language", "audio_format", "sample_rate", "format", "multichannel", "channels", "diarize", "keyterm", "filler_words", "vad_threshold":
		default:
			writeSpeechError(c, http.StatusBadRequest, fmt.Sprintf("unsupported transcription parameter: %s", key))
			return
		}
		if len(values) == 1 {
			_ = doc.Set(key, values[0])
		} else {
			_ = doc.Set(key, values)
		}
	}
	files := form.File["file"]
	if len(files) != 1 || len(form.File) != 1 || files[0].Size == 0 {
		writeSpeechError(c, http.StatusBadRequest, "exactly one non-empty file is required")
		return
	}
	if files[0].Size > maxTranscriptionFile {
		writeSpeechError(c, http.StatusRequestEntityTooLarge, "audio file exceeds 25 MiB")
		return
	}
	file, err := files[0].Open()
	if err != nil {
		writeSpeechError(c, http.StatusBadRequest, "cannot open audio file")
		return
	}
	data, errRead := io.ReadAll(io.LimitReader(file, maxTranscriptionFile+1))
	errClose := file.Close()
	if errRead != nil || errClose != nil {
		writeSpeechError(c, http.StatusBadRequest, "cannot read audio file")
		return
	}
	if len(data) > maxTranscriptionFile {
		writeSpeechError(c, http.StatusRequestEntityTooLarge, "audio file exceeds 25 MiB")
		return
	}
	_ = doc.Set("model", helps.XAITranscriptionModel)
	_ = doc.Set("file", map[string]string{"filename": files[0].Filename, "content_type": files[0].Header.Get("Content-Type"), "data": base64.StdEncoding.EncodeToString(data)})
	ctx, cancel := h.GetContextWithCancel(h, c, context.Background())
	defer cancel(nil)
	response, upstreamHeaders, errMsg := h.ExecuteWithAuthManager(ctx, helps.XAITranscriptionFormat, helps.XAITranscriptionModel, doc.Bytes(), "")
	if errMsg != nil {
		h.WriteErrorResponse(c, errMsg)
		return
	}
	handlers.WriteUpstreamHeaders(c.Writer.Header(), upstreamHeaders)
	c.Header("Content-Type", "application/json")
	c.Writer.Header().Del("Content-Length")
	_, _ = c.Writer.Write(response)
}
