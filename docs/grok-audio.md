# Grok audio APIs

CPA supports xAI text-to-speech and file transcription using existing xAI credentials. Requests use the usual CPA client authentication. OAuth access depends on the account's upstream permissions. Successful OAuth calls do not establish whether usage is included in a subscription or billed separately.

## File transcription

Upload one non-empty audio file to `POST /v1/audio/transcriptions` or `POST /v1/stt`:

```sh
curl http://127.0.0.1:8317/v1/audio/transcriptions \
  -H "Authorization: Bearer $CPA_API_KEY" \
  -F model=grok-voice-transcribe-2.0 \
  -F language=ko \
  -F file=@recording.m4a
```

The default model is `grok-voice-transcribe-2.0`. Files are limited to 25 MiB and the complete multipart body to 26 MiB. A lower global request-body limit still applies. The JSON response includes `text`, `language`, `duration`, and word timestamps as provided by xAI.

The supported `response_format` is `json` (the default). Streaming, subtitle formats, OpenAI-specific `prompt`/`temperature` parameters, and URL inputs are not supported. Native xAI fields include `language`, `audio_format`, `sample_rate`, `format`, `multichannel`, `channels`, `diarize`, `keyterm`, `filler_words`, and `vad_threshold`. Repeat `keyterm` for multiple terms.

Both routes use the normal authentication manager. The executor sends requests to the official `/v1/stt` API rather than the CLI chat proxy. Custom credential base URLs are respected. Payload rules use protocol `openai` and source format `openai-transcription`. Rules run after request normalization, before multipart framing. The `file` field is represented as `{filename, content_type, data}` with base64-encoded `data`. Filtering required file data produces a request error rather than restoring it. The executor writes the file part after all option fields.

Transcription uses the existing usage reporter. Audio duration remains in the response. This change does not add audio-duration billing or pricing calculations. Standalone execution is tested. CLIProxyAPIHome dispatch and real-time WebSocket transcription are not verified by this change.

## Text-to-speech

The existing `POST /v1/audio/speech` route returns audio:

```sh
curl http://127.0.0.1:8317/v1/audio/speech \
  -H "Authorization: Bearer $CPA_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"grok-tts","input":"안녕하세요.","voice":"nova","language":"ko"}' \
  -o speech.mp3
```

`POST /v1/tts` also accepts xAI-native `text` and `voice_id` fields. See the [xAI TTS documentation](https://docs.x.ai/developers/model-capabilities/audio/text-to-speech) and [STT documentation](https://docs.x.ai/developers/model-capabilities/audio/speech-to-text) for upstream capabilities.
