package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/romariosribeiro/wirely-api/internal/engine"
)

func (s *Server) publicDownloadReceivedMedia(w http.ResponseWriter, r *http.Request) {
	s.downloadReceivedFile(w, r, "media")
}

func (s *Server) publicDownloadMessageThumbnail(w http.ResponseWriter, r *http.Request) {
	s.downloadReceivedFile(w, r, "thumbnail")
}

func (s *Server) publicDownloadGroupHistoryBundle(w http.ResponseWriter, r *http.Request) {
	s.downloadReceivedFile(w, r, "group-history")
}

func (s *Server) downloadReceivedFile(w http.ResponseWriter, r *http.Request, kind string) {
	instanceID, ok := s.authenticateInstanceRequest(w, r)
	if !ok {
		return
	}
	if s.receivedMedia == nil {
		writeError(w, http.StatusServiceUnavailable, "received media storage is unavailable")
		return
	}
	messageID := r.PathValue("messageID")
	var media engine.ReceivedMedia
	var err error
	switch kind {
	case "thumbnail":
		media, err = s.receivedMedia.OpenMessageThumbnail(r.Context(), instanceID, messageID)
	case "group-history":
		media, err = s.receivedMedia.OpenGroupHistoryBundle(r.Context(), instanceID, r.PathValue("groupJID"), messageID)
	default:
		media, err = s.receivedMedia.OpenReceivedMedia(r.Context(), instanceID, messageID)
	}
	if errors.Is(err, engine.ErrReceivedMediaNotFound) {
		writeError(w, http.StatusNotFound, "received media not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to open received media")
		return
	}
	defer media.File.Close()
	switch r.URL.Query().Get("format") {
	case "", "file":
		disposition := "inline"
		if kind == "group-history" {
			disposition = "attachment"
		}
		w.Header().Set("Content-Type", media.MIMEType)
		w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": media.FileName}))
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, media.FileName, media.SavedAt, media.File)
	case "base64":
		writeReceivedMediaBase64(w, messageID, media)
	default:
		writeError(w, http.StatusUnprocessableEntity, "format must be file or base64")
	}
}

func writeReceivedMediaBase64(w http.ResponseWriter, messageID string, media engine.ReceivedMedia) {
	quotedID, _ := json.Marshal(messageID)
	quotedType, _ := json.Marshal(media.Kind)
	quotedMIME, _ := json.Marshal(media.MIMEType)
	quotedName, _ := json.Marshal(media.FileName)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("{\"messageId\":" + string(quotedID) + ",\"type\":" + string(quotedType) +
		",\"mimetype\":" + string(quotedMIME) + ",\"fileName\":" + string(quotedName) +
		",\"size\":" + strconv.FormatInt(media.Size, 10) + ",\"data\":\""))
	encoder := base64.NewEncoder(base64.StdEncoding, w)
	_, copyErr := io.Copy(encoder, media.File)
	closeErr := encoder.Close()
	if copyErr == nil && closeErr == nil {
		_, _ = w.Write([]byte("\"}"))
	}
}
