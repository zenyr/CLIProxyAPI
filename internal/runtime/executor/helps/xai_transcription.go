package helps

import (
	"bytes"
	"fmt"
	"mime"
	"mime/multipart"
	"net/textproto"
	"sort"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/ojson"
)

const XAITranscriptionFormat = "openai-transcription"
const XAITranscriptionModel = "grok-voice-transcribe-2.0"

// EncodeXAITranscription frames the finalized fields with the audio file last.
func EncodeXAITranscription(doc *ojson.Doc) ([]byte, string, error) {
	fields := ojson.ParseBytes(doc.Bytes()).Map()
	file := fields["file"]
	if !file.IsObject() || file.Get("filename").String() == "" {
		return nil, "", fmt.Errorf("transcription requires a file with filename and base64 data")
	}
	data, errDecode := base64.StdEncoding.DecodeString(file.Get("data").String())
	if errDecode != nil || len(data) == 0 {
		return nil, "", fmt.Errorf("transcription file must contain non-empty base64 data")
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		if key != "file" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for _, key := range keys {
		value := fields[key]
		values := []ojson.Result{value}
		if value.IsArray() {
			values = value.Array()
		}
		for _, item := range values {
			if item.IsObject() || item.IsArray() {
				return nil, "", fmt.Errorf("transcription field %s must be a scalar", key)
			}
			if err := writer.WriteField(key, item.String()); err != nil {
				return nil, "", err
			}
		}
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": file.Get("filename").String()}))
	contentType := file.Get("content_type").String()
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header.Set("Content-Type", contentType)
	part, errPart := writer.CreatePart(header)
	if errPart != nil {
		return nil, "", errPart
	}
	if _, errWrite := part.Write(data); errWrite != nil {
		return nil, "", errWrite
	}
	if errClose := writer.Close(); errClose != nil {
		return nil, "", errClose
	}
	return buffer.Bytes(), writer.FormDataContentType(), nil
}
