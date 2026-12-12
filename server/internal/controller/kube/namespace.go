package kube

import (
	"bytes"
	"errors"

	"google.golang.org/protobuf/encoding/protowire"
)

// kubectl create namespace uses the typed v1 client and sends a Kubernetes
// protobuf envelope. Only TypeMeta, Namespace.metadata and its string fields
// are needed here. Custom resources use kubectl's JSON dynamic client.
func DecodeNamespace(data []byte) (Object, error) {
	var obj Object
	invalid := errors.New("invalid v1 Namespace protobuf")
	data, ok := bytes.CutPrefix(data, []byte("k8s\x00"))
	if !ok {
		return obj, invalid
	}
	wrapper := wireFields(data)
	typ := wireFields(wrapper.first(1))
	if string(typ.first(1)) != "v1" || string(typ.first(2)) != "Namespace" {
		return obj, invalid
	}
	namespace := wireFields(wrapper.first(2))
	meta := wireFields(namespace.first(1))
	if len(meta.first(1)) == 0 {
		return obj, invalid
	}
	obj.APIVersion, obj.Kind = "v1", "Namespace"
	obj.Meta.Name = string(meta.first(1))
	obj.Meta.Namespace = string(meta.first(3))
	obj.Meta.UID = string(meta.first(5))
	obj.Meta.Version = string(meta.first(6))
	for number, dst := range map[protowire.Number]*map[string]string{11: &obj.Meta.Labels, 12: &obj.Meta.Annotations} {
		if len(meta[number]) > 0 {
			*dst = map[string]string{}
		}
		for _, pair := range meta[number] {
			entry := wireFields(pair)
			if len(entry.first(1)) == 0 {
				return obj, invalid
			}
			(*dst)[string(entry.first(1))] = string(entry.first(2))
		}
	}
	return obj, nil
}

type fields map[protowire.Number][][]byte

func (f fields) first(number protowire.Number) []byte {
	if len(f[number]) == 1 {
		return f[number][0]
	}
	return nil
}
func wireFields(b []byte) fields {
	f := fields{}
	for len(b) > 0 {
		n, t, k := protowire.ConsumeTag(b)
		if k < 0 {
			return nil
		}
		b = b[k:]
		size := protowire.ConsumeFieldValue(n, t, b)
		if size < 0 {
			return nil
		}
		if t == protowire.BytesType {
			v, _ := protowire.ConsumeBytes(b)
			f[n] = append(f[n], v)
		}
		b = b[size:]
	}
	return f
}
