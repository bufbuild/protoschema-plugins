// Copyright 2024-2026 Buf Technologies, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package pubsub

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/bufbuild/protoschema-plugins/internal/protoschema/golden"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

func TestPubSubGolden(t *testing.T) {
	t.Parallel()
	dirPath := filepath.FromSlash("../../testdata/pubsub")
	testDescs, err := golden.GetTestDescriptors("../../testdata")
	require.NoError(t, err)
	for _, testDesc := range testDescs {
		filePath := filepath.Join(dirPath, string(testDesc.FullName()))
		data, err := Generate(testDesc)
		require.NoError(t, err)
		err = golden.CheckGolden(fmt.Sprintf("%s.%s", filePath, FileExtension), data)
		require.NoError(t, err)
	}
}

func TestPubSubRoundtrip(t *testing.T) {
	t.Parallel()
	inputMessageDescriptors, err := golden.GetTestDescriptors("../../testdata")
	require.NoError(t, err)
	for _, inputMessageDescriptor := range inputMessageDescriptors {
		var generatedMessageDescriptor protoreflect.MessageDescriptor
		{
			generatedFileDescriptor, err := generateFileDescriptor(inputMessageDescriptor)
			require.NoError(t, err)
			messages := generatedFileDescriptor.Messages()
			require.Equal(t, 1, messages.Len())
			generatedMessageDescriptor = messages.Get(0)
		}

		// Forward.
		inMessage := dynamicpb.NewMessage(inputMessageDescriptor)
		populate(t, inMessage, 10)
		binaryPayload, err := proto.Marshal(inMessage)
		require.NoError(t, err)

		outMessage := dynamicpb.NewMessage(generatedMessageDescriptor)
		err = proto.Unmarshal(binaryPayload, outMessage)
		require.NoError(t, err)
		requireNoUnknownFields(t, outMessage)

		// Backward.
		binaryPayload, err = proto.Marshal(outMessage)
		require.NoError(t, err)

		roundtrippedMessage := dynamicpb.NewMessage(inputMessageDescriptor)
		err = proto.Unmarshal(binaryPayload, roundtrippedMessage)
		require.NoError(t, err)
		require.True(t, proto.Equal(inMessage, roundtrippedMessage))
		requireNoUnknownFields(t, roundtrippedMessage)
	}
}

func requireNoUnknownFields(t *testing.T, message protoreflect.Message) {
	t.Helper()
	require.Empty(t, message.GetUnknown(), "%s has unknown fields", message.Descriptor().FullName())
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case field.IsMap():
			if field.MapValue().Message() != nil {
				value.Map().Range(func(_ protoreflect.MapKey, mapValue protoreflect.Value) bool {
					requireNoUnknownFields(t, mapValue.Message())
					return true
				})
			}
		case field.IsList():
			if field.Message() != nil {
				list := value.List()
				for i := range list.Len() {
					requireNoUnknownFields(t, list.Get(i).Message())
				}
			}
		case field.Message() != nil:
			requireNoUnknownFields(t, value.Message())
		}
		return true
	})
}

func populate(t *testing.T, message protoreflect.Message, depth int) {
	t.Helper()
	if depth == 0 {
		return
	}
	fields := message.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		if field.IsMap() {
			populateMap(t, message.Mutable(field).Map(), field, depth)
			continue
		}
		if field.IsList() {
			populateList(t, message.Mutable(field).List(), field, depth)
			continue
		}
		switch field.Kind() {
		case protoreflect.MessageKind, protoreflect.GroupKind:
			populate(t, message.Mutable(field).Message(), depth-1)
		default:
			message.Set(field, scalarValue(t, field))
		}
	}
}

func populateList(t *testing.T, list protoreflect.List, field protoreflect.FieldDescriptor, depth int) {
	t.Helper()
	for range 2 {
		switch field.Kind() {
		case protoreflect.MessageKind, protoreflect.GroupKind:
			populate(t, list.AppendMutable().Message(), depth-1)
		default:
			list.Append(scalarValue(t, field))
		}
	}
}

func populateMap(t *testing.T, mapValue protoreflect.Map, field protoreflect.FieldDescriptor, depth int) {
	t.Helper()
	key := scalarValue(t, field.MapKey()).MapKey()
	valueField := field.MapValue()
	switch valueField.Kind() {
	case protoreflect.MessageKind:
		populate(t, mapValue.Mutable(key).Message(), depth-1)
	default:
		mapValue.Set(key, scalarValue(t, valueField))
	}
}

func scalarValue(t *testing.T, field protoreflect.FieldDescriptor) protoreflect.Value {
	t.Helper()
	switch field.Kind() {
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(true)
	case protoreflect.EnumKind:
		return protoreflect.ValueOfEnum(protoreflect.EnumNumber(1))
	case protoreflect.Int32Kind:
		return protoreflect.ValueOfInt32(1)
	case protoreflect.Sint32Kind:
		return protoreflect.ValueOfInt32(2)
	case protoreflect.Uint32Kind:
		return protoreflect.ValueOfUint32(3)
	case protoreflect.Int64Kind:
		return protoreflect.ValueOfInt64(4)
	case protoreflect.Sint64Kind:
		return protoreflect.ValueOfInt64(5)
	case protoreflect.Uint64Kind:
		return protoreflect.ValueOfUint64(6)
	case protoreflect.Sfixed32Kind:
		return protoreflect.ValueOfInt32(7)
	case protoreflect.Fixed32Kind:
		return protoreflect.ValueOfUint32(7)
	case protoreflect.FloatKind:
		return protoreflect.ValueOfFloat32(8)
	case protoreflect.Sfixed64Kind:
		return protoreflect.ValueOfInt64(9)
	case protoreflect.Fixed64Kind:
		return protoreflect.ValueOfUint64(10)
	case protoreflect.DoubleKind:
		return protoreflect.ValueOfFloat64(11)
	case protoreflect.StringKind:
		return protoreflect.ValueOfString("foo")
	case protoreflect.BytesKind:
		return protoreflect.ValueOfBytes([]byte("foo"))
	default:
		require.FailNow(t, "unexpected scalar field kind", field.Kind().GoString())
		return protoreflect.Value{}
	}
}
