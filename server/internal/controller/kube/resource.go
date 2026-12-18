package kube

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type Metadata struct {
	OwnerReferences []Map             `json:"ownerReferences,omitempty"`
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace,omitempty"`
	UID             string            `json:"uid,omitempty"`
	Created         string            `json:"creationTimestamp,omitempty"`
	Version         string            `json:"resourceVersion,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
	Annotations     map[string]string `json:"annotations,omitempty"`
}
type Object struct {
	APIVersion string   `json:"apiVersion"`
	Kind       string   `json:"kind"`
	Meta       Metadata `json:"metadata"`
	Spec       Map      `json:"spec,omitempty"`
	Status     Map      `json:"status,omitempty"`
	Cells      []any    `json:"-"`
	Editable   bool     `json:"-"`
	Managed    bool     `json:"-"`
	RevisionID string   `json:"-"`
}

var dnsLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func ValidName(name string) bool { return dnsLabel.MatchString(name) }

// Reserve the x- prefix for an injective encoding of opaque business IDs.
func Name(id string) string {
	if ValidName(id) && !strings.HasPrefix(id, "x-") {
		return id
	}
	b := []byte(id)
	if len(b) > 120 {
		h := sha256.Sum256(b)
		return "x-h" + hex.EncodeToString(h[:])
	}
	return "x-" + hex.EncodeToString(b)
}
func ID(name string) string {
	if strings.HasPrefix(name, "x-") {
		b, err := hex.DecodeString(name[2:])
		if err == nil && Name(string(b)) == name {
			return string(b)
		}
	}
	return name
}
func New(d Resource, ns, id string, created int64, spec Map, status any, cells ...any) Object {
	var state Map
	if status != nil {
		raw, _ := json.Marshal(status)
		_ = json.Unmarshal(raw, &state)
		delete(state, "workspace_id")
	}
	m := Metadata{Name: Name(id), Namespace: ns, UID: id}
	if ns == "" {
		m.Name = id
	}
	if created > 0 {
		m.Created = time.Unix(created, 0).UTC().Format(time.RFC3339)
	}
	return Object{APIVersion: d.Version(), Kind: d.Kind, Meta: m, Spec: spec, Status: state, Cells: cells}
}
func (o *Object) Revision() {
	o.Meta.Version = ""
	b, _ := json.Marshal(o)
	digest := sha256.Sum256(append(b, o.RevisionID...))
	o.Meta.Version = hex.EncodeToString(digest[:16])
}
func Matches(m Metadata, selector string) bool {
	for _, part := range strings.Split(selector, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, val, eq := strings.Cut(part, "=")
		negate := strings.HasSuffix(key, "!") || strings.HasPrefix(key, "!")
		key = strings.Trim(key, "! ")
		got, exists := m.Labels[key]
		if (exists && (!eq || got == strings.TrimPrefix(val, "="))) == negate {
			return false
		}
	}
	return true
}
func Response(r *http.Request, d Resource, rows []Object, list bool) any {
	if !strings.Contains(r.Header.Get("Accept"), "as=Table") {
		if !list {
			return rows[0]
		}
		return Map{"apiVersion": d.Version(), "kind": d.Kind + "List", "metadata": Map{}, "items": rows}
	}
	cols := []Map{{"name": "Name", "type": "string", "format": "name", "priority": 0, "description": "Resource name"}}
	for _, name := range d.Columns {
		cols = append(cols, Map{"name": name, "type": "string", "priority": 0})
	}
	table := []Map{}
	for _, o := range rows {
		cells := []string{o.Meta.Name}
		for _, v := range o.Cells {
			cells = append(cells, fmt.Sprint(v))
		}
		table = append(table, Map{"cells": cells, "object": Map{"apiVersion": "meta.k8s.io/v1", "kind": "PartialObjectMetadata", "metadata": o.Meta}})
	}
	return Map{"kind": "Table", "apiVersion": "meta.k8s.io/v1", "metadata": Map{}, "columnDefinitions": cols, "rows": table}
}
func Error(w http.ResponseWriter, code int, msg string) {
	reason := map[int]string{400: "BadRequest", 401: "Unauthorized", 403: "Forbidden", 404: "NotFound", 405: "MethodNotAllowed", 409: "Conflict", 415: "UnsupportedMediaType", 422: "Invalid", 500: "InternalError"}[code]
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(Map{"kind": "Status", "apiVersion": "v1", "status": "Failure", "code": code, "reason": reason, "message": msg, "error": msg})
}

func DeviceName(id string) string { return strings.Replace(id, "dev_", "dev-", 1) }
func DeviceID(name string) string {
	if strings.HasPrefix(name, "dev-") {
		return "dev_" + name[4:]
	}
	return name
}
