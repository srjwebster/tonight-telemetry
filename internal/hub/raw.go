package hub

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	telemetryv1 "github.com/srjwebster/tonight-telemetry/gen"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// UnknownField describes a protobuf wire field emitted by the game that is not
// mapped in proto/sc_telemetry.proto.
type UnknownField struct {
	Path      string `json:"path"`
	FieldNum  int32  `json:"fieldNum"`
	WireType  string `json:"wireType"`
	SizeBytes int    `json:"sizeBytes,omitempty"`
	Varint    uint64 `json:"varint,omitempty"`
	Preview   string `json:"preview,omitempty"`
}

// RawSnapshot holds the latest decoded TelemetryStreamResponse as protojson
// alongside any unmapped protobuf wire fields.
type RawSnapshot struct {
	GameConnected bool            `json:"gameConnected"`
	ReceivedAt    int64           `json:"receivedAt"`
	FrameCount    uint64          `json:"frameCount"`
	Frame         json.RawMessage `json:"frame,omitempty"`
	UnknownFields []UnknownField  `json:"unknownFields,omitempty"`
}

var rawJSONOpts = protojson.MarshalOptions{
	UseProtoNames:   true,
	EmitUnpopulated: false,
}

func buildRawSnapshot(frame *telemetryv1.TelemetryStreamResponse, count uint64, now time.Time) RawSnapshot {
	snap := RawSnapshot{
		GameConnected: true,
		ReceivedAt:    now.UnixMilli(),
		FrameCount:    count,
	}
	if frame == nil {
		return snap
	}

	clone, ok := proto.Clone(frame).(*telemetryv1.TelemetryStreamResponse)
	if !ok || clone == nil {
		return snap
	}
	if clone.Actor != nil && clone.Actor.State != nil {
		clone.Actor.State.PlayerName = ""
	}

	if b, err := rawJSONOpts.Marshal(clone); err == nil {
		snap.Frame = json.RawMessage(b)
	}
	snap.UnknownFields = collectUnknownFields(clone.ProtoReflect(), "root")
	return snap
}

func collectUnknownFields(msg protoreflect.Message, path string) []UnknownField {
	var out []UnknownField
	if raw := msg.GetUnknown(); len(raw) > 0 {
		out = append(out, decodeUnknownBytes(raw, path)...)
	}
	msg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Kind() != protoreflect.MessageKind && fd.Kind() != protoreflect.GroupKind {
			return true
		}
		childPath := path + "." + string(fd.Name())
		switch {
		case fd.IsList():
			list := v.List()
			for i := 0; i < list.Len(); i++ {
				out = append(out, collectUnknownFields(list.Get(i).Message(), fmt.Sprintf("%s[%d]", childPath, i))...)
			}
		case fd.IsMap():
			// No map fields in sc_telemetry.proto.
		default:
			out = append(out, collectUnknownFields(v.Message(), childPath)...)
		}
		return true
	})
	return out
}

func decodeUnknownBytes(b []byte, path string) []UnknownField {
	var out []UnknownField
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		uf := UnknownField{
			Path:     path,
			FieldNum: int32(num),
			WireType: wireTypeName(typ),
		}
		switch typ {
		case protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return out
			}
			uf.Varint = v
			b = b[m:]
	case protowire.Fixed32Type:
		v, m := protowire.ConsumeFixed32(b)
		if m < 0 {
			return out
		}
		uf.SizeBytes = 4
		uf.Varint = uint64(v)
		uf.Preview = fmt.Sprintf("float32=%.4g", math.Float32frombits(v))
		b = b[m:]
	case protowire.Fixed64Type:
		v, m := protowire.ConsumeFixed64(b)
		if m < 0 {
			return out
		}
		uf.SizeBytes = 8
		uf.Varint = v
		uf.Preview = fmt.Sprintf("float64=%.6g", math.Float64frombits(v))
		b = b[m:]
	case protowire.BytesType:
		v, m := protowire.ConsumeBytes(b)
		if m < 0 {
			return out
		}
		uf.SizeBytes = len(v)
		if nested, ok := tryDecodeNested(v, fmt.Sprintf("%s.%d", path, num)); ok {
			b = b[m:]
			out = append(out, nested...)
			continue
		}
		uf.Preview = previewBytes(v)
		b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return out
			}
			b = b[m:]
		}
		out = append(out, uf)
	}
	return out
}

func wireTypeName(t protowire.Type) string {
	switch t {
	case protowire.VarintType:
		return "varint"
	case protowire.Fixed32Type:
		return "fixed32"
	case protowire.Fixed64Type:
		return "fixed64"
	case protowire.BytesType:
		return "bytes"
	case protowire.StartGroupType:
		return "start_group"
	case protowire.EndGroupType:
		return "end_group"
	default:
		return fmt.Sprintf("type(%d)", t)
	}
}

func tryDecodeNested(b []byte, path string) ([]UnknownField, bool) {
	if len(b) < 2 || isPrintableUTF8(b) {
		return nil, false
	}
	var out []UnknownField
	rem := b
	for len(rem) > 0 {
		num, typ, n := protowire.ConsumeTag(rem)
		if n < 0 || num <= 0 || num > 536870911 {
			return nil, false
		}
		rem = rem[n:]
		uf := UnknownField{
			Path:     path,
			FieldNum: int32(num),
			WireType: wireTypeName(typ),
		}
		switch typ {
		case protowire.VarintType:
			v, m := protowire.ConsumeVarint(rem)
			if m < 0 {
				return nil, false
			}
			uf.Varint = v
			rem = rem[m:]
			out = append(out, uf)
		case protowire.Fixed32Type:
			v, m := protowire.ConsumeFixed32(rem)
			if m < 0 {
				return nil, false
			}
			uf.SizeBytes = 4
			uf.Varint = uint64(v)
			uf.Preview = fmt.Sprintf("float32=%.4g", math.Float32frombits(v))
			rem = rem[m:]
			out = append(out, uf)
		case protowire.Fixed64Type:
			v, m := protowire.ConsumeFixed64(rem)
			if m < 0 {
				return nil, false
			}
			uf.SizeBytes = 8
			uf.Varint = v
			uf.Preview = fmt.Sprintf("float64=%.6g", math.Float64frombits(v))
			rem = rem[m:]
			out = append(out, uf)
		case protowire.BytesType:
			v, m := protowire.ConsumeBytes(rem)
			if m < 0 {
				return nil, false
			}
			rem = rem[m:]
			if nested, ok := tryDecodeNested(v, fmt.Sprintf("%s.%d", path, num)); ok {
				out = append(out, nested...)
			} else {
				uf.SizeBytes = len(v)
				uf.Preview = previewBytes(v)
				out = append(out, uf)
			}
		default:
			return nil, false
		}
	}
	return out, len(out) > 0
}

func isPrintableUTF8(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if r < 0x20 && r != '\t' && r != '\n' {
			return false
		}
	}
	return true
}

func previewBytes(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if isPrintableUTF8(b) {
		return strings.TrimSpace(string(b))
	}
	return hex.EncodeToString(b)
}
