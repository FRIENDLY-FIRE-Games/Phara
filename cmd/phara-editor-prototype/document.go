package main

import (
	"net/http"

	"phara/internal/collaboration"
)

func (d *editor) readDocument(w http.ResponseWriter, _ *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	doc, err := loadDoc(d.state.Update)
	if err != nil {
		http.Error(w, "cannot read checkpoint", http.StatusInternalServerError)
		return
	}
	defer doc.Destroy()
	body, err := collaboration.Body(doc)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("ETag", d.tag())
	_, _ = w.Write(append(body, '\n'))
}
