package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/antst/go-yjs/crdt"
)

const maxBody = 2 << 20

type checkpoint struct {
	Revision uint64 `json:"revision"`
	Update   []byte `json:"update"`
}

type editor struct {
	mu      sync.Mutex
	path    string
	state   checkpoint
	blocked map[string]bool
}

func main() {
	port := flag.Int("port", 8090, "loopback port")
	path := flag.String("data", "data/editor-prototype.json", "prototype checkpoint")
	assets := flag.String("assets", "prototype/editor", "prototype web assets")
	flag.Parse()
	state, err := readCheckpoint(*path)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	doc := &editor{path: *path, state: state, blocked: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(*assets, "index.html"))
	})
	mux.HandleFunc("GET /editor.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(*assets, "dist", "editor.js"))
	})
	mux.HandleFunc("GET /attachments/att-release-check.png", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(*assets, "fixture.png"))
	})
	mux.HandleFunc("GET /api/editor", doc.read)
	mux.HandleFunc("GET /api/editor/document", doc.readDocument)
	mux.HandleFunc("POST /api/editor", doc.write)
	mux.HandleFunc("PUT /api/editor", doc.write)
	mux.HandleFunc("POST /api/editor/permission", doc.changePermission)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != listener.Addr().String() {
			http.Error(w, "use the loopback address printed by the prototype", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
	fmt.Println("http://" + listener.Addr().String())
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second}
	log.Fatal(server.Serve(listener))
}

func (d *editor) read(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.respond(w, r.Header.Get("X-Phara-Author"))
}

func (d *editor) write(w http.ResponseWriter, r *http.Request) {
	author := r.Header.Get("X-Phara-Author")
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		http.Error(w, "expected a binary Yjs V1 update", http.StatusUnsupportedMediaType)
		return
	}
	update, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "cannot read update", http.StatusBadRequest)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !canWrite(author) || d.blocked[author] {
		http.Error(w, "editing permission revoked", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodPut && r.Header.Get("If-Match") != d.tag() {
		http.Error(w, "document changed", http.StatusPreconditionFailed)
		return
	}
	doc, err := loadDoc(d.state.Update)
	if err != nil {
		http.Error(w, "cannot read checkpoint", http.StatusInternalServerError)
		return
	}
	if err := crdt.ApplyUpdate(doc, update, nil); err != nil {
		http.Error(w, "invalid update", http.StatusBadRequest)
		return
	}
	next, err := crdt.EncodeStateAsUpdate(doc, nil)
	if err != nil || len(next) > maxBody {
		http.Error(w, "cannot encode checkpoint within the prototype limit", http.StatusBadRequest)
		return
	}
	if !bytes.Equal(next, d.state.Update) {
		state := checkpoint{Revision: d.state.Revision + 1, Update: next}
		if err := saveCheckpoint(d.path, state); err != nil {
			log.Printf("save prototype checkpoint: %v", err)
			http.Error(w, "cannot save checkpoint", http.StatusInternalServerError)
			return
		}
		d.state = state
	}
	d.respond(w, author)
}

func (d *editor) changePermission(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Phara-Author") != "demo-controller" {
		http.Error(w, "prototype controls are required", http.StatusForbidden)
		return
	}
	author := r.URL.Query().Get("author")
	allow := r.URL.Query().Get("allow")
	if !canWrite(author) || (allow != "true" && allow != "false") {
		http.Error(w, "invalid permission selection", http.StatusBadRequest)
		return
	}
	d.mu.Lock()
	d.blocked[author] = allow == "false"
	d.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func canWrite(author string) bool {
	return author == "anna" || author == "boris" || author == "cli"
}

func (d *editor) tag() string { return fmt.Sprintf(`"%d"`, d.state.Revision) }

func (d *editor) respond(w http.ResponseWriter, author string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("ETag", d.tag())
	_ = json.NewEncoder(w).Encode(struct {
		checkpoint
		Writable bool `json:"writable"`
	}{d.state, canWrite(author) && !d.blocked[author]})
}

func loadDoc(update []byte) (*crdt.Doc, error) {
	doc := crdt.NewDoc("phara-editor-prototype")
	doc.GetXMLFragment("default")
	return doc, crdt.ApplyUpdate(doc, update, nil)
}

func readCheckpoint(path string) (checkpoint, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		update, err := crdt.EncodeStateAsUpdate(crdt.NewDoc("phara-editor-prototype"), nil)
		return checkpoint{Update: update}, err
	}
	if err != nil {
		return checkpoint{}, err
	}
	var state checkpoint
	if err := json.Unmarshal(data, &state); err != nil {
		return checkpoint{}, err
	}
	if len(state.Update) == 0 || len(state.Update) > maxBody {
		return checkpoint{}, errors.New("invalid prototype checkpoint size")
	}
	_, err = loadDoc(state.Update)
	return state, err
}

func saveCheckpoint(path string, state checkpoint) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".editor-checkpoint-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := json.NewEncoder(file).Encode(state); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
