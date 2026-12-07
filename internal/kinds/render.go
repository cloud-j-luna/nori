// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"go.ate.dev/substrate/pkg/client/clientset/versioned/scheme"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"

	"github.com/cloud-j-luna/nori/internal/termtext"
)

const redacted = "[redacted]"

// render returns obj as YAML for the describe view. Proto fields marked
// debug_redact, such as EnvVar.value, read [redacted]. Kubernetes objects
// drop metadata.managedFields and always carry apiVersion and kind. Every
// key and string is sanitized for the terminal before encoding, which also
// keeps C1 characters, which YAML rejects, from failing the encoding.
func render(obj any) (string, error) {
	switch o := obj.(type) {
	case proto.Message:
		return renderProto(o)
	case runtime.Object:
		return renderKube(o)
	}
	return "", fmt.Errorf("render: unsupported object %T", obj)
}

func renderProto(m proto.Message) (string, error) {
	b, err := protojson.Marshal(m)
	if err != nil {
		return "", err
	}
	tree, err := decodeTree(b)
	if err != nil {
		return "", err
	}
	redact(m.ProtoReflect(), tree)
	return encodeTree(tree)
}

func decodeTree(b []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var tree map[string]any
	err := dec.Decode(&tree)
	return tree, err
}

func encodeTree(tree map[string]any) (string, error) {
	out, err := yaml.Marshal(sanitizeTree(tree))
	return string(out), err
}

// sanitizeTree sanitizes every key and string of a decoded JSON value. Keys
// use SanitizeKey, so two keys never merge into one. A string keeps its line
// breaks, which YAML encodes safely; a tab shows as \t, since the describe
// view is where the operator inspects exact values, and spaces would hide it.
func sanitizeTree(v any) any {
	switch t := v.(type) {
	case string:
		lines := strings.Split(t, "\n")
		for i, l := range lines {
			lines[i] = termtext.Sanitize(l)
		}
		return strings.Join(lines, "\n")
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[termtext.SanitizeKey(k)] = sanitizeTree(x)
		}
		return out
	case []any:
		for i, x := range t {
			t[i] = sanitizeTree(x)
		}
	}
	return v
}

// redact walks msg and its protojson form side by side and replaces the
// value of every debug_redact field, at any depth, with [redacted].
func redact(msg protoreflect.Message, tree map[string]any) {
	msg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		key := fd.JSONName()
		node, ok := tree[key]
		if !ok {
			return true
		}
		if fd.Options().(*descriptorpb.FieldOptions).GetDebugRedact() {
			tree[key] = redacted
			return true
		}
		switch {
		case fd.IsMap():
			if fd.MapValue().Kind() != protoreflect.MessageKind {
				return true
			}
			entries, _ := node.(map[string]any)
			v.Map().Range(func(k protoreflect.MapKey, mv protoreflect.Value) bool {
				if sub, ok := entries[k.String()].(map[string]any); ok {
					redact(mv.Message(), sub)
				}
				return true
			})
		case fd.IsList():
			if fd.Kind() != protoreflect.MessageKind {
				return true
			}
			items, _ := node.([]any)
			for i := 0; i < v.List().Len() && i < len(items); i++ {
				if sub, ok := items[i].(map[string]any); ok {
					redact(v.List().Get(i).Message(), sub)
				}
			}
		case fd.Kind() == protoreflect.MessageKind:
			if sub, ok := node.(map[string]any); ok {
				redact(v.Message(), sub)
			}
		}
		return true
	})
}

func renderKube(o runtime.Object) (string, error) {
	o = o.DeepCopyObject()
	if m, err := meta.Accessor(o); err == nil {
		m.SetManagedFields(nil)
	}
	if gvks, _, err := scheme.Scheme.ObjectKinds(o); err == nil && o.GetObjectKind().GroupVersionKind().Empty() {
		o.GetObjectKind().SetGroupVersionKind(gvks[0])
	}
	b, err := json.Marshal(o)
	if err != nil {
		return "", err
	}
	tree, err := decodeTree(b)
	if err != nil {
		return "", err
	}
	return encodeTree(tree)
}
