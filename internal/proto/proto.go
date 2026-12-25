package proto

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// FieldDef mirrors protobufjs Root.toJSON() field descriptors.
type FieldDef struct {
	ID   uint32 `json:"id"`
	Type string `json:"type"`
	Rule string `json:"rule,omitempty"`
}

// JSONNode mirrors protobufjs Root.toJSON() tree nodes.
type JSONNode struct {
	Fields map[string]FieldDef  `json:"fields,omitempty"`
	Values map[string]int32     `json:"values,omitempty"`
	Nested map[string]*JSONNode `json:"nested,omitempty"`
}

// Enum represents a protobuf enum definition.
type Enum struct {
	Name       string
	Values     map[string]int32
	ValuesByID map[int32]string
}

type resolvedField struct {
	name         string
	id           uint32
	typeName     string
	repeated     bool
	resolvedType *Type
	resolvedEnum *Enum
	wireType     uint32
	packable     bool
}

// Type represents a protobuf message definition.
type Type struct {
	Name       string
	fullName   string
	rawFields  map[string]FieldDef
	fieldsByID map[uint32]*resolvedField
	fieldsList []*resolvedField
	resolved   bool
	root       *Root
}

// Message is a decoded dynamic protobuf message that marshals to JSON
// identically to odota/core's protobufjs JSON format (snake_case keys,
// 64-bit ints as strings, enums as names, bytes as base64, wire-present fields only).
type Message struct {
	Type   *Type
	Fields map[string]any
}

// GetInt32 returns a field as int32 if present.
func (m *Message) GetInt32(name string) (int32, bool) {
	if m == nil {
		return 0, false
	}
	v, ok := m.Fields[name]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case int32:
		return n, true
	case uint32:
		return int32(n), true
	case int:
		return int32(n), true
	case int64:
		return int32(n), true
	default:
		return 0, false
	}
}

// GetUint32 returns a field as uint32 if present.
func (m *Message) GetUint32(name string) (uint32, bool) {
	if m == nil {
		return 0, false
	}
	v, ok := m.Fields[name]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case uint32:
		return n, true
	case int32:
		return uint32(n), true
	case int:
		return uint32(n), true
	default:
		return 0, false
	}
}

// GetString returns a field as string if present.
func (m *Message) GetString(name string) string {
	if m == nil {
		return ""
	}
	if v, ok := m.Fields[name].(string); ok {
		return v
	}
	return ""
}

// GetBytes returns a field as []byte if present.
func (m *Message) GetBytes(name string) []byte {
	if m == nil {
		return nil
	}
	if v, ok := m.Fields[name].([]byte); ok {
		return v
	}
	return nil
}

// GetFloat32 returns a field as float32 if present.
func (m *Message) GetFloat32(name string) float32 {
	if m == nil {
		return 0
	}
	if v, ok := m.Fields[name].(float32); ok {
		return v
	}
	return 0
}

// GetMessage returns a nested message field if present.
func (m *Message) GetMessage(name string) *Message {
	if m == nil {
		return nil
	}
	if v, ok := m.Fields[name].(*Message); ok {
		return v
	}
	return nil
}

// GetRepeated returns a repeated field slice if present.
func (m *Message) GetRepeated(name string) []any {
	if m == nil {
		return nil
	}
	if v, ok := m.Fields[name].([]any); ok {
		return v
	}
	return nil
}

// MarshalJSON serializes the message matching odota/core's ProtoType.toJSONObject.
func (m *Message) MarshalJSON() ([]byte, error) {
	if m == nil {
		return []byte("null"), nil
	}
	out := make(map[string]any, len(m.Fields))
	for _, field := range m.Type.fieldsList {
		val, exists := m.Fields[field.name]
		if !exists || val == nil {
			continue
		}
		if field.repeated {
			if slice, ok := val.([]any); ok {
				converted := make([]any, len(slice))
				for i, item := range slice {
					converted[i] = field.valueToJSON(item)
				}
				out[field.name] = converted
				continue
			}
		}
		out[field.name] = field.valueToJSON(val)
	}
	return json.Marshal(out)
}

func (f *resolvedField) valueToJSON(val any) any {
	if f.resolvedEnum != nil {
		if num, ok := val.(int32); ok {
			if name, found := f.resolvedEnum.ValuesByID[num]; found {
				return name
			}
			return num
		}
	}
	if f.typeName == "bytes" {
		if b, ok := val.([]byte); ok {
			return base64.StdEncoding.EncodeToString(b)
		}
	}
	return val
}

// Root holds all parsed protobuf types and enums.
type Root struct {
	types map[string]*Type
	enums map[string]*Enum
}

// FromJSONBytes parses a protobufjs JSON descriptor into a resolved Root.
func FromJSONBytes(data []byte) (*Root, error) {
	var node JSONNode
	if err := json.Unmarshal(data, &node); err != nil {
		return nil, err
	}
	return FromJSON(&node)
}

// FromJSON builds a resolved Root from a JSONNode tree.
func FromJSON(node *JSONNode) (*Root, error) {
	r := &Root{
		types: make(map[string]*Type),
		enums: make(map[string]*Enum),
	}
	r.registerNode(node, "")
	if err := r.ResolveAll(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Root) registerNode(node *JSONNode, prefix string) {
	if node == nil || len(node.Nested) == 0 {
		return
	}
	for name, child := range node.Nested {
		fullName := prefix + "." + name
		if len(child.Values) > 0 {
			byID := make(map[int32]string, len(child.Values))
			// Sort keys for deterministic alias resolution if multiple names share an ID
			keys := make([]string, 0, len(child.Values))
			for k := range child.Values {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				v := child.Values[k]
				if _, exists := byID[v]; !exists {
					byID[v] = k
				}
			}
			r.enums[fullName] = &Enum{
				Name:       name,
				Values:     child.Values,
				ValuesByID: byID,
			}
		} else if child.Fields != nil {
			r.types[fullName] = &Type{
				Name:       name,
				fullName:   fullName,
				rawFields:  child.Fields,
				fieldsByID: make(map[uint32]*resolvedField),
				root:       r,
			}
		}
		if len(child.Nested) > 0 {
			r.registerNode(child, fullName)
		}
	}
}

// ResolveAll resolves all field type references across all registered types.
func (r *Root) ResolveAll() error {
	for _, t := range r.types {
		if err := t.resolve(); err != nil {
			return err
		}
	}
	return nil
}

// LookupType looks up a message type by name.
func (r *Root) LookupType(name string) (*Type, error) {
	key := name
	if !strings.HasPrefix(key, ".") {
		key = "." + key
	}
	t, ok := r.types[key]
	if !ok {
		return nil, fmt.Errorf("protobuf type not found: %s", name)
	}
	return t, nil
}

// LookupEnum looks up an enum by name.
func (r *Root) LookupEnum(name string) (*Enum, error) {
	key := name
	if !strings.HasPrefix(key, ".") {
		key = "." + key
	}
	e, ok := r.enums[key]
	if !ok {
		return nil, fmt.Errorf("protobuf enum not found: %s", name)
	}
	return e, nil
}

func (r *Root) resolveRef(scope, ref string) (*Type, *Enum, error) {
	if strings.HasPrefix(ref, ".") {
		if t, ok := r.types[ref]; ok {
			return t, nil, nil
		}
		if e, ok := r.enums[ref]; ok {
			return nil, e, nil
		}
		return nil, nil, fmt.Errorf("unresolved protobuf reference: %s", ref)
	}
	current := scope
	for {
		candidate := current + "." + ref
		if t, ok := r.types[candidate]; ok {
			return t, nil, nil
		}
		if e, ok := r.enums[candidate]; ok {
			return nil, e, nil
		}
		if current == "" {
			break
		}
		lastDot := strings.LastIndexByte(current, '.')
		if lastDot > 0 {
			current = current[:lastDot]
		} else {
			current = ""
		}
	}
	return nil, nil, fmt.Errorf("unresolved protobuf reference: %s (from %s)", ref, scope)
}

func isScalarType(t string) bool {
	switch t {
	case "double", "float", "int32", "int64", "uint32", "uint64",
		"sint32", "sint64", "fixed32", "fixed64", "sfixed32", "sfixed64",
		"bool", "string", "bytes":
		return true
	default:
		return false
	}
}

func wireTypeFor(typeName string, rt *Type, re *Enum) (uint32, error) {
	if re != nil {
		return 0, nil
	}
	if rt != nil {
		return 2, nil
	}
	switch typeName {
	case "int32", "int64", "uint32", "uint64", "sint32", "sint64", "bool":
		return 0, nil
	case "fixed64", "sfixed64", "double":
		return 1, nil
	case "string", "bytes":
		return 2, nil
	case "fixed32", "sfixed32", "float":
		return 5, nil
	default:
		return 0, fmt.Errorf("unknown protobuf type: %s", typeName)
	}
}

func isPackable(typeName string, rt *Type, re *Enum) bool {
	if re != nil {
		return true
	}
	if rt != nil {
		return false
	}
	return typeName != "string" && typeName != "bytes"
}

func (t *Type) resolve() error {
	if t.resolved {
		return nil
	}
	t.resolved = true
	for name, def := range t.rawFields {
		var rt *Type
		var re *Enum
		if !isScalarType(def.Type) {
			var err error
			rt, re, err = t.root.resolveRef(t.fullName, def.Type)
			if err != nil {
				return err
			}
		}
		wt, err := wireTypeFor(def.Type, rt, re)
		if err != nil {
			return err
		}
		f := &resolvedField{
			name:         name,
			id:           def.ID,
			typeName:     def.Type,
			repeated:     def.Rule == "repeated",
			resolvedType: rt,
			resolvedEnum: re,
			wireType:     wt,
			packable:     isPackable(def.Type, rt, re),
		}
		t.fieldsByID[def.ID] = f
		t.fieldsList = append(t.fieldsList, f)
	}
	sort.Slice(t.fieldsList, func(i, j int) bool {
		return t.fieldsList[i].id < t.fieldsList[j].id
	})
	return nil
}

// Encode serializes a field map into protobuf wire format.
func (t *Type) Encode(msg map[string]any) ([]byte, error) {
	if err := t.resolve(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	for _, field := range t.fieldsList {
		val, ok := msg[field.name]
		if !ok || val == nil {
			continue
		}
		if field.repeated {
			switch slice := val.(type) {
			case []any:
				for _, item := range slice {
					if item != nil {
						if err := encodeSingle(&buf, field, item); err != nil {
							return nil, err
						}
					}
				}
			case []map[string]any:
				for _, item := range slice {
					if item != nil {
						if err := encodeSingle(&buf, field, item); err != nil {
							return nil, err
						}
					}
				}
			default:
				return nil, fmt.Errorf("field %s expects slice, got %T", field.name, val)
			}
		} else {
			if err := encodeSingle(&buf, field, val); err != nil {
				return nil, err
			}
		}
	}
	return buf.Bytes(), nil
}

func appendVarint(buf *bytes.Buffer, v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	buf.Write(tmp[:n])
}

func appendTag(buf *bytes.Buffer, fieldID, wireType uint32) {
	appendVarint(buf, uint64((fieldID<<3)|wireType))
}

func toInt64(val any) (int64, error) {
	switch v := val.(type) {
	case int:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case int64:
		return v, nil
	case uint:
		return int64(v), nil
	case uint32:
		return int64(v), nil
	case uint64:
		return int64(v), nil
	case float64:
		return int64(v), nil
	case string:
		return strconv.ParseInt(v, 10, 64)
	default:
		return 0, fmt.Errorf("cannot convert %T to int64", val)
	}
}

func toUint64(val any) (uint64, error) {
	switch v := val.(type) {
	case int:
		return uint64(v), nil
	case int32:
		return uint64(v), nil
	case int64:
		return uint64(v), nil
	case uint:
		return uint64(v), nil
	case uint32:
		return uint64(v), nil
	case uint64:
		return v, nil
	case float64:
		return uint64(v), nil
	case string:
		return strconv.ParseUint(v, 10, 64)
	default:
		return 0, fmt.Errorf("cannot convert %T to uint64", val)
	}
}

func encodeSingle(buf *bytes.Buffer, field *resolvedField, val any) error {
	if field.resolvedEnum != nil {
		var num int32
		if s, ok := val.(string); ok {
			if v, exists := field.resolvedEnum.Values[s]; exists {
				num = v
			} else {
				parsed, err := strconv.ParseInt(s, 10, 32)
				if err != nil {
					return err
				}
				num = int32(parsed)
			}
		} else {
			n, err := toInt64(val)
			if err != nil {
				return err
			}
			num = int32(n)
		}
		appendTag(buf, field.id, 0)
		appendVarint(buf, uint64(int64(num)))
		return nil
	}

	if field.resolvedType != nil {
		var subMap map[string]any
		switch m := val.(type) {
		case map[string]any:
			subMap = m
		case *Message:
			subMap = m.Fields
		default:
			return fmt.Errorf("submessage field %s expects map[string]any, got %T", field.name, val)
		}
		encoded, err := field.resolvedType.Encode(subMap)
		if err != nil {
			return err
		}
		appendTag(buf, field.id, 2)
		appendVarint(buf, uint64(len(encoded)))
		buf.Write(encoded)
		return nil
	}

	appendTag(buf, field.id, field.wireType)
	switch field.typeName {
	case "uint32":
		n, err := toUint64(val)
		if err != nil {
			return err
		}
		appendVarint(buf, uint64(uint32(n)))
	case "int32":
		n, err := toInt64(val)
		if err != nil {
			return err
		}
		appendVarint(buf, uint64(int64(int32(n))))
	case "sint32":
		n, err := toInt64(val)
		if err != nil {
			return err
		}
		i := int32(n)
		appendVarint(buf, uint64((uint32(i)<<1)^uint32(i>>31)))
	case "uint64":
		n, err := toUint64(val)
		if err != nil {
			return err
		}
		appendVarint(buf, n)
	case "int64":
		n, err := toInt64(val)
		if err != nil {
			return err
		}
		appendVarint(buf, uint64(n))
	case "sint64":
		n, err := toInt64(val)
		if err != nil {
			return err
		}
		appendVarint(buf, (uint64(n)<<1)^uint64(n>>63))
	case "bool":
		b, ok := val.(bool)
		if !ok {
			return fmt.Errorf("bool field %s got %T", field.name, val)
		}
		if b {
			appendVarint(buf, 1)
		} else {
			appendVarint(buf, 0)
		}
	case "fixed32":
		n, err := toUint64(val)
		if err != nil {
			return err
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(n))
		buf.Write(b[:])
	case "sfixed32":
		n, err := toInt64(val)
		if err != nil {
			return err
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(int32(n)))
		buf.Write(b[:])
	case "float":
		var f float32
		switch v := val.(type) {
		case float32:
			f = v
		case float64:
			f = float32(v)
		case int:
			f = float32(v)
		default:
			return fmt.Errorf("float field %s got %T", field.name, val)
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], math.Float32bits(f))
		buf.Write(b[:])
	case "fixed64":
		n, err := toUint64(val)
		if err != nil {
			return err
		}
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], n)
		buf.Write(b[:])
	case "sfixed64":
		n, err := toInt64(val)
		if err != nil {
			return err
		}
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], uint64(n))
		buf.Write(b[:])
	case "double":
		var d float64
		switch v := val.(type) {
		case float64:
			d = v
		case float32:
			d = float64(v)
		case int:
			d = float64(v)
		default:
			return fmt.Errorf("double field %s got %T", field.name, val)
		}
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], math.Float64bits(d))
		buf.Write(b[:])
	case "string":
		s, ok := val.(string)
		if !ok {
			s = fmt.Sprint(val)
		}
		appendVarint(buf, uint64(len(s)))
		buf.WriteString(s)
	case "bytes":
		var raw []byte
		switch v := val.(type) {
		case []byte:
			raw = v
		case string:
			var err error
			raw, err = base64.StdEncoding.DecodeString(v)
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("bytes field %s got %T", field.name, val)
		}
		appendVarint(buf, uint64(len(raw)))
		buf.Write(raw)
	default:
		return fmt.Errorf("unsupported protobuf field type: %s", field.typeName)
	}
	return nil
}

type reader struct {
	buf []byte
	pos int
}

func (r *reader) varint() (uint64, error) {
	v, n := binary.Uvarint(r.buf[r.pos:])
	if n <= 0 {
		return 0, errors.New("truncated or invalid varint in protobuf")
	}
	r.pos += n
	return v, nil
}

func (r *reader) fixed32() (uint32, error) {
	if r.pos+4 > len(r.buf) {
		return 0, errors.New("truncated fixed32 in protobuf")
	}
	v := binary.LittleEndian.Uint32(r.buf[r.pos : r.pos+4])
	r.pos += 4
	return v, nil
}

func (r *reader) fixed64() (uint64, error) {
	if r.pos+8 > len(r.buf) {
		return 0, errors.New("truncated fixed64 in protobuf")
	}
	v := binary.LittleEndian.Uint64(r.buf[r.pos : r.pos+8])
	r.pos += 8
	return v, nil
}

func (r *reader) bytes() ([]byte, error) {
	length, err := r.varint()
	if err != nil {
		return nil, err
	}
	if length > uint64(len(r.buf)-r.pos) {
		return nil, errors.New("truncated length-delimited field in protobuf")
	}
	out := make([]byte, length)
	copy(out, r.buf[r.pos:r.pos+int(length)])
	r.pos += int(length)
	return out, nil
}

func (r *reader) skip(wireType uint32) error {
	switch wireType {
	case 0:
		_, err := r.varint()
		return err
	case 1:
		if r.pos+8 > len(r.buf) {
			return errors.New("truncated 64-bit field while skipping")
		}
		r.pos += 8
		return nil
	case 2:
		length, err := r.varint()
		if err != nil {
			return err
		}
		if length > uint64(len(r.buf)-r.pos) {
			return errors.New("truncated length-delimited field while skipping")
		}
		r.pos += int(length)
		return nil
	case 5:
		if r.pos+4 > len(r.buf) {
			return errors.New("truncated 32-bit field while skipping")
		}
		r.pos += 4
		return nil
	default:
		return fmt.Errorf("unsupported protobuf wire type: %d", wireType)
	}
}

// Decode decodes protobuf wire bytes into a Message.
func (t *Type) Decode(data []byte) (*Message, error) {
	if err := t.resolve(); err != nil {
		return nil, err
	}
	r := &reader{buf: data}
	fields := make(map[string]any)

	for r.pos < len(r.buf) {
		tag, err := r.varint()
		if err != nil {
			return nil, err
		}
		fieldID := uint32(tag >> 3)
		wireType := uint32(tag & 7)
		field, ok := t.fieldsByID[fieldID]
		if !ok {
			if err := r.skip(wireType); err != nil {
				return nil, err
			}
			continue
		}

		if field.repeated {
			var arr []any
			if existing, exists := fields[field.name]; exists {
				arr = existing.([]any)
			}
			if wireType == 2 && field.packable {
				packedLen, err := r.varint()
				if err != nil {
					return nil, err
				}
				if packedLen > uint64(len(r.buf)-r.pos) {
					return nil, errors.New("truncated packed repeated field in protobuf")
				}
				packedEnd := r.pos + int(packedLen)
				for r.pos < packedEnd {
					v, err := decodeSingle(r, field)
					if err != nil {
						return nil, err
					}
					arr = append(arr, v)
				}
			} else {
				v, err := decodeSingle(r, field)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			fields[field.name] = arr
		} else {
			v, err := decodeSingle(r, field)
			if err != nil {
				return nil, err
			}
			fields[field.name] = v
		}
	}

	return &Message{
		Type:   t,
		Fields: fields,
	}, nil
}

func decodeSingle(r *reader, field *resolvedField) (any, error) {
	if field.resolvedEnum != nil {
		v, err := r.varint()
		if err != nil {
			return nil, err
		}
		return int32(v), nil
	}
	if field.resolvedType != nil {
		length, err := r.varint()
		if err != nil {
			return nil, err
		}
		if length > uint64(len(r.buf)-r.pos) {
			return nil, errors.New("truncated submessage in protobuf")
		}
		sub := r.buf[r.pos : r.pos+int(length)]
		r.pos += int(length)
		return field.resolvedType.Decode(sub)
	}
	switch field.typeName {
	case "uint32":
		v, err := r.varint()
		return uint32(v), err
	case "int32":
		v, err := r.varint()
		return int32(v), err
	case "sint32":
		v, err := r.varint()
		u := uint32(v)
		return int32((u >> 1) ^ -(u & 1)), err
	case "uint64":
		v, err := r.varint()
		return strconv.FormatUint(v, 10), err
	case "int64":
		v, err := r.varint()
		return strconv.FormatInt(int64(v), 10), err
	case "sint64":
		v, err := r.varint()
		s := int64((v >> 1) ^ -(v & 1))
		return strconv.FormatInt(s, 10), err
	case "bool":
		v, err := r.varint()
		return v != 0, err
	case "fixed32":
		return r.fixed32()
	case "sfixed32":
		v, err := r.fixed32()
		return int32(v), err
	case "float":
		v, err := r.fixed32()
		return math.Float32frombits(v), err
	case "fixed64":
		v, err := r.fixed64()
		return strconv.FormatUint(v, 10), err
	case "sfixed64":
		v, err := r.fixed64()
		return strconv.FormatInt(int64(v), 10), err
	case "double":
		v, err := r.fixed64()
		return math.Float64frombits(v), err
	case "string":
		b, err := r.bytes()
		if err != nil {
			return nil, err
		}
		return string(b), nil
	case "bytes":
		return r.bytes()
	default:
		return nil, fmt.Errorf("unsupported protobuf field type: %s", field.typeName)
	}
}
