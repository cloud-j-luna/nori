// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"strings"
	"testing"

	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// secretMapMessage builds a message whose only debug_redact field sits in a
// map value, a shape no ateapi message has yet.
func secretMapMessage(t *testing.T) *dynamicpb.Message {
	t.Helper()
	fdp := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("redact_test.proto"),
		Package: proto.String("redacttest"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Inner"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("secret"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), JsonName: proto.String("secret"), Options: &descriptorpb.FieldOptions{DebugRedact: proto.Bool(true)}},
					{Name: proto.String("label"), Number: proto.Int32(2), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), JsonName: proto.String("label")},
				},
			},
			{
				Name: proto.String("Outer"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("byname"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), TypeName: proto.String(".redacttest.Outer.BynameEntry"), JsonName: proto.String("byname")},
				},
				NestedType: []*descriptorpb.DescriptorProto{{
					Name:    proto.String("BynameEntry"),
					Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
					Field: []*descriptorpb.FieldDescriptorProto{
						{Name: proto.String("key"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), JsonName: proto.String("key")},
						{Name: proto.String("value"), Number: proto.Int32(2), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), TypeName: proto.String(".redacttest.Inner"), JsonName: proto.String("value")},
					},
				}},
			},
		},
	}
	fd, err := protodesc.NewFile(fdp, nil)
	if err != nil {
		t.Fatal(err)
	}
	outer := fd.Messages().ByName("Outer")
	inner := dynamicpb.NewMessage(fd.Messages().ByName("Inner"))
	inner.Set(inner.Descriptor().Fields().ByName("secret"), protoreflect.ValueOfString("hunter2"))
	inner.Set(inner.Descriptor().Fields().ByName("label"), protoreflect.ValueOfString("visible-label"))
	msg := dynamicpb.NewMessage(outer)
	m := msg.Mutable(outer.Fields().ByName("byname")).Map()
	m.Set(protoreflect.ValueOfString("db").MapKey(), protoreflect.ValueOfMessage(inner))
	return msg
}

func TestRenderRedacts(t *testing.T) {
	templates, err := fakeate.LoadTemplates("kind/actor-template.json")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		obj     proto.Message
		want    []string
		missing []string
	}{
		{"template env values", templates[0], []string{"name: ANTHROPIC_API_KEY", "value: '[redacted]'", "name: opencode-agent"}, []string{"scrubbed"}},
		{"top level field", &ateapi.MintActorJwtResponse{ActorJwt: "eyJhbGciOi"}, []string{"actorJwt: '[redacted]'"}, []string{"eyJhbGciOi"}},
		{"map value field", secretMapMessage(t), []string{"secret: '[redacted]'", "label: visible-label", "db:"}, []string{"hunter2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := render(tt.obj)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
			for _, m := range tt.missing {
				if strings.Contains(out, m) {
					t.Errorf("output leaks %q:\n%s", m, out)
				}
			}
		})
	}
}

func TestRenderLeavesSourceIntact(t *testing.T) {
	templates, err := fakeate.LoadTemplates("kind/actor-template.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := render(templates[0]); err != nil {
		t.Fatal(err)
	}
	if got := templates[0].GetContainers()[0].GetEnv()[0].GetValue(); got != "scrubbed" {
		t.Fatalf("Render changed the source object: env value = %q", got)
	}
}

func TestRenderWorkerPoolWithoutManagedFields(t *testing.T) {
	pool := loadPools(t, "kind/workerpool.json")[0]
	pool.ManagedFields = []metav1.ManagedFieldsEntry{{Manager: "kubectl-client-side-apply", Operation: metav1.ManagedFieldsOperationUpdate}}
	out, err := render(pool)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"name: opencode-workers", "readyReplicas: 2", "type: Resolved"} {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "managedFields") || strings.Contains(out, "kubectl-client-side-apply") {
		t.Fatalf("output has managedFields:\n%s", out)
	}
	if len(pool.ManagedFields) != 1 {
		t.Fatal("Render cleared managedFields on the source object")
	}
}

func TestRenderWorkerPoolWithoutTypeMeta(t *testing.T) {
	pool := loadPools(t, "kind/workerpool.json")[0]
	pool.TypeMeta = metav1.TypeMeta{}
	out, err := render(pool)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "apiVersion: ate.dev/v1\nkind: WorkerPool\n") {
		t.Fatalf("output does not start with apiVersion and kind:\n%s", out)
	}
	if pool.Kind != "" {
		t.Fatal("Render set the kind on the source object")
	}
}

func TestRenderSanitizes(t *testing.T) {
	const hostile = "\x1b]52;c;cm0=\x07\u009b2J\u009d0;t\u009c\u202Eexe\r"
	actor := &ateapi.Actor{
		Metadata: &ateapi.ResourceMetadata{Name: "luna"},
		Status:   &ateapi.ActorStatus{Crash: &ateapi.ActorCrash{Message: hostile + "\nsecond line"}},
	}
	pool := loadPools(t, "kind/workerpool.json")[0]
	pool.Annotations = map[string]string{"note": hostile}
	pool.Labels = map[string]string{"k\x1b[2J": "v"}
	for name, obj := range map[string]any{"proto": actor, "kube": pool} {
		t.Run(name, func(t *testing.T) {
			out, err := render(obj)
			if err != nil {
				t.Fatalf("render failed on control characters: %v", err)
			}
			unsafe := func(r rune) bool { return (r < 0x20 && r != '\n') || (r >= 0x7f && r < 0xa0) || r == '\u202E' }
			if i := strings.IndexFunc(out, unsafe); i >= 0 {
				t.Fatalf("unsafe character survives at %d:\n%q", i, out)
			}
			if !strings.Contains(out, "]52;c;cm0=") {
				t.Fatalf("output lost the visible text:\n%s", out)
			}
		})
	}
	if out, _ := render(actor); !strings.Contains(out, "second line") {
		t.Fatalf("line breaks lost:\n%s", out)
	}
	if out, _ := render(pool); !strings.Contains(out, `k\x1b[2J: v`) {
		t.Fatalf("sanitized label key lost:\n%s", out)
	}
}

func TestRenderKeepsKeysThatSanitizeAlike(t *testing.T) {
	pool := loadPools(t, "kind/workerpool.json")[0]
	pool.Annotations = map[string]string{"note": "plain", "note\u200e": "marked", `note\u200e`: "literal", "tab": "a\tb"}
	out, err := render(pool)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"note: plain", `note\u200e: marked`, `note\\u200e: literal`, `tab: a\tb`} {
		if !strings.Contains(out, want) {
			t.Errorf("describe lacks %q:\n%s", want, out)
		}
	}
}

func TestRenderUnsupported(t *testing.T) {
	if _, err := render(struct{}{}); err == nil {
		t.Fatal("Render accepted a plain struct")
	}
}
