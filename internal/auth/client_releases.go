package auth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"regexp"
)

const maxClientReleaseBytes = 512 << 20

var releaseHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

type clientRelease struct {
	Platform     string `json:"platform"`
	Version      string `json:"version"`
	Build        int    `json:"build"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
	Signature    string `json:"signature"`
	DownloadPath string `json:"downloadPath,omitempty"`
}

type clientReleaseCatalog struct {
	Windows clientRelease `json:"windows"`
	Android clientRelease `json:"android"`
}

func releaseFilename(platform string) string {
	switch platform {
	case "windows":
		return "Phara-Setup.exe"
	case "android":
		return "Phara.apk"
	default:
		return ""
	}
}

func (r clientRelease) valid(platform string) bool {
	signature, err := base64.StdEncoding.DecodeString(r.Signature)
	return releaseFilename(platform) != "" && r.Platform == platform &&
		r.Build > 0 && r.Build <= 2100000000 && r.Version == fmt.Sprintf("1.0.%d", r.Build) &&
		r.Size > 0 && r.Size <= maxClientReleaseBytes && releaseHash.MatchString(r.SHA256) &&
		err == nil && (len(signature) == 256 || len(signature) == 384 || len(signature) == 512) &&
		r.DownloadPath == ""
}

func readClientRelease(files fs.FS, platform string) (clientRelease, error) {
	var release clientRelease
	if releaseFilename(platform) == "" {
		return release, fs.ErrNotExist
	}
	file, err := files.Open("latest.json")
	if err != nil {
		return release, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16385))
	if err != nil {
		return release, err
	}
	if len(data) > 16384 {
		return release, errors.New("release metadata too large")
	}
	var catalog clientReleaseCatalog
	if err := json.Unmarshal(data, &catalog); err != nil {
		return release, err
	}
	if platform == "windows" {
		release = catalog.Windows
	} else {
		release = catalog.Android
	}
	if !release.valid(platform) {
		return release, fs.ErrNotExist
	}
	return release, nil
}

func (r clientRelease) filePath() string {
	return path.Join("builds", r.Version, releaseFilename(r.Platform))
}

func openClientRelease(files fs.FS, r clientRelease) (fs.File, fs.FileInfo, error) {
	file, err := files.Open(r.filePath())
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != r.Size {
		file.Close()
		return nil, nil, fs.ErrNotExist
	}
	return file, info, nil
}

// RegisterClientReleases serves immutable release files published by the build pipeline.
// Authentication is checked before inspecting metadata or opening any artifact.
func (s *Service) RegisterClientReleases(mux *http.ServeMux, files fs.FS) {
	mux.HandleFunc("GET /api/client-releases/{platform}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.requireAccount(w, r); !ok {
			return
		}
		release, err := readClientRelease(files, r.PathValue("platform"))
		if err == nil {
			file, _, openErr := openClientRelease(files, release)
			err = openErr
			if err == nil {
				file.Close()
			}
		}
		if err != nil {
			respond(w, http.StatusNotFound, map[string]string{"error": "release-unavailable"})
			return
		}
		release.DownloadPath = "/api/client-releases/" + release.Platform + "/" + release.Version + "/download"
		respond(w, http.StatusOK, release)
	})
	mux.HandleFunc("GET /api/client-releases/{platform}/{version}/download", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.requireAccount(w, r); !ok {
			return
		}
		release, err := readClientRelease(files, r.PathValue("platform"))
		if err != nil || release.Version != r.PathValue("version") {
			respond(w, http.StatusNotFound, map[string]string{"error": "release-unavailable"})
			return
		}
		file, info, err := openClientRelease(files, release)
		if err != nil {
			respond(w, http.StatusNotFound, map[string]string{"error": "release-unavailable"})
			return
		}
		defer file.Close()
		src, ok := file.(io.ReadSeeker)
		if !ok {
			internalError(w, errors.New("release file is not seekable"))
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+releaseFilename(release.Platform)+`"`)
		http.ServeContent(w, r, releaseFilename(release.Platform), info.ModTime(), src)
	})
}
