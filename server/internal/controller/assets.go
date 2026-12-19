package controller

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"gorm.io/gorm"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/asset"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/router"
)

func (s *Server) writeAsset(w http.ResponseWriter, status int, result any, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, router.ErrCategory), errors.Is(err, permission.ErrInvalid), errors.Is(err, asset.ErrInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, gorm.ErrDuplicatedKey):
		writeErr(w, 409, "数据源标识已存在")
	case errors.Is(err, file.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "资产已有新版本，请刷新后再发布")
	case errors.Is(err, file.ErrTooLarge), errors.As(err, &tooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, "文件超过大小限制")
	case errors.Is(err, asset.ErrStorageUnavailable):
		writeErr(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, database.ErrNotFound):
		writeErr(w, http.StatusNotFound, "资产、会话或文件版本不存在")
	case err != nil:
		s.log.Printf("asset: %v", err)
		writeErr(w, http.StatusInternalServerError, "资产操作失败")
	case status == http.StatusNoContent:
		w.WriteHeader(status)
	default:
		writeJSON(w, status, result)
	}
}

func (s *Server) handleAssets(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		filters, ok := readFilterGroups[sdk.AssetFilterGroups](w, r)
		if !ok {
			return
		}
		result, err := s.service.AssetService.List(r.Context(), currentUser(r), filters)
		s.writeAsset(w, 200, result, err)
		return
	}
	var input sdk.CreateAsset
	if err := readMessageJSON(r, &input); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	result, err := s.service.AssetService.Collect(r.Context(), currentUser(r), input)
	s.writeAsset(w, 201, result, err)
}

func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.Method == http.MethodDelete {
		s.writeAsset(w, 204, nil, s.service.AssetService.Delete(r.Context(), currentUser(r), id))
		return
	}
	result, err := s.service.AssetService.Get(r.Context(), currentUser(r), id)
	s.writeAsset(w, 200, result, err)
}

func (s *Server) handleAssetVersions(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.handleAssetUpload(w, r)
		return
	}
	result, err := s.service.AssetService.Versions(r.Context(), currentUser(r), r.PathValue("id"))
	s.writeAsset(w, 200, result, err)
}

func (s *Server) handleAssetUpload(w http.ResponseWriter, r *http.Request) {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "multipart/form-data" {
		writeErr(w, 415, "需要 multipart/form-data")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.AttachmentMaxBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			s.writeAsset(w, 0, nil, err)
		} else {
			writeErr(w, 400, "multipart 格式不合法")
		}
		return
	}
	defer r.MultipartForm.RemoveAll()
	files := r.MultipartForm.File["file"]
	if len(files) != 1 || len(r.MultipartForm.File) != 1 {
		writeErr(w, 400, "必须上传一个 file")
		return
	}
	id := r.PathValue("id")
	for key, values := range r.MultipartForm.Value {
		allowed := key == "category" || key == "code" || key == "name" || key == "kind" || key == "description" || key == "access"
		if id != "" {
			allowed = key == "base_version"
		}
		if !allowed || len(values) != 1 {
			writeErr(w, 400, "未知或重复的 multipart 字段")
			return
		}
	}
	var access []sdk.AccessGrant
	if _, ok := r.MultipartForm.Value["access"]; ok {
		dec := json.NewDecoder(strings.NewReader(r.PostFormValue("access")))
		dec.DisallowUnknownFields()
		if dec.Decode(&access) != nil || access == nil || dec.Decode(new(any)) != io.EOF {
			writeErr(w, 400, "invalid access")
			return
		}
	}
	var base int64
	if id != "" {
		base, err = strconv.ParseInt(r.PostFormValue("base_version"), 10, 64)
		if err != nil || base <= 0 {
			writeErr(w, 400, "base_version 必须是正整数")
			return
		}
	}
	src, err := files[0].Open()
	if err != nil {
		s.writeAsset(w, 0, nil, err)
		return
	}
	defer src.Close()
	result, err := s.service.AssetService.Upload(r.Context(), currentUser(r), id, base, sdk.AssetUpload{Category: r.PostFormValue("category"), Access: access, Code: r.PostFormValue("code"), Name: r.PostFormValue("name"), Kind: r.PostFormValue("kind"), Description: r.PostFormValue("description"), Filename: files[0].Filename}, src, s.cfg.AttachmentMaxBytes)
	s.writeAsset(w, 201, result, err)
}

func (s *Server) assetRevision(r *http.Request) (sdk.AssetVersion, error) {
	version, err := strconv.ParseInt(r.PathValue("version"), 10, 64)
	if err != nil || version <= 0 {
		return sdk.AssetVersion{}, database.ErrNotFound
	}
	if resourceCredential(r) {
		return s.service.RunService.AssetForCredential(r.Context(), requestToken(r), r.PathValue("id"), version)
	}
	return s.service.AssetService.Version(r.Context(), s.service.DB, currentUser(r), r.PathValue("id"), version)
}

func (s *Server) handleAssetVersion(w http.ResponseWriter, r *http.Request) {
	v, err := s.assetRevision(r)
	s.writeAsset(w, 200, v, err)
}

func (s *Server) handleAssetContent(w http.ResponseWriter, r *http.Request) {
	use, err := s.assetRevision(r)
	if err != nil {
		s.writeAsset(w, 0, nil, err)
		return
	}
	stream, size, err := s.service.AssetService.Open(r.Context(), use)
	if err != nil {
		s.writeAsset(w, 0, nil, err)
		return
	}
	defer stream.Close()
	w.Header().Set("Content-Type", use.ContentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": use.Filename}))
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = s.copyResource(w, r, stream)
}
