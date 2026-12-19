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

package jsonschema

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	testv1 "github.com/bufbuild/protoschema-plugins/internal/gen/proto/buf/protoschema/test/v1"
	"github.com/bufbuild/protoschema-plugins/internal/gen/proto/bufext/cel/expr/conformance/proto3"
	"github.com/bufbuild/protoschema-plugins/internal/protoschema/golden"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/yaml.v3"
)

func TestJSONSchemaGolden(t *testing.T) {
	t.Parallel()
	dirPath := filepath.FromSlash("../../testdata/jsonschema")
	testDescs, err := golden.GetTestDescriptors("../../testdata")
	require.NoError(t, err)
	generator := NewGenerator()
	for _, testDesc := range testDescs {
		err = generator.Add(testDesc)
		require.NoError(t, err)
	}

	schemas := generator.Generate()
	require.NoError(t, err)
	for name, jsonSchema := range schemas {
		// Serialize the JSON
		data, err := json.MarshalIndent(jsonSchema, "", "  ")
		require.NoError(t, err)

		filePath := filepath.Join(dirPath, generator.FileName(name))
		err = golden.CheckGolden(filePath, string(data)+"\n")
		require.NoError(t, err)
	}
}

func TestTitle(t *testing.T) {
	t.Parallel()
	require.Equal(t, "Foo", nameToTitle("Foo"))
	require.Equal(t, "Foo Bar", nameToTitle("FooBar"))
	require.Equal(t, "foo Bar", nameToTitle("fooBar"))
	require.Equal(t, "Foo Bar Baz", nameToTitle("FooBarBaz"))
	require.Equal(t, "FOO Bar", nameToTitle("FOOBar"))
	require.Equal(t, "U Int64 Value", nameToTitle("UInt64Value"))
	require.Equal(t, "Uint64 Value", nameToTitle("Uint64Value"))
	require.Equal(t, "FOO", nameToTitle("FOO"))
}

func TestConstraints(t *testing.T) {
	t.Parallel()
	schemaPath := filepath.FromSlash("../../testdata/jsonschema/buf.protoschema.test.v1.ConstraintTests.schema.json")
	bundledSchemaPath := filepath.FromSlash("../../testdata/jsonschema/buf.protoschema.test.v1.ConstraintTests.schema.bundle.json")
	testPath := filepath.FromSlash("../../testdata/jsonschema-doc/test.ConstraintTests.yaml")
	expectedPath := filepath.FromSlash("../../testdata/jsonschema-doc/test.ConstraintTests.txt")
	expectedBundledPath := filepath.FromSlash("../../testdata/jsonschema-doc/test.ConstraintTests.bundle.txt")
	compiler := jsonschema.NewCompiler()
	schema, err := compiler.Compile(schemaPath)
	require.NoError(t, err)
	bundledSchema, err := compiler.Compile(bundledSchemaPath)
	require.NoError(t, err)

	yamlData, err := os.ReadFile(testPath)
	require.NoError(t, err)
	var jsonData map[string]any
	err = yaml.Unmarshal(yamlData, &jsonData)
	require.NoError(t, err)

	assertValidation(t, schema, jsonData, expectedPath)
	assertValidation(t, bundledSchema, jsonData, expectedBundledPath)
}

func assertValidation(t *testing.T, schema *jsonschema.Schema, jsonData map[string]any, expectedPath string) {
	t.Helper()
	expectedData, err := os.ReadFile(expectedPath)
	require.NoError(t, err)
	err = schema.Validate(jsonData)
	require.Error(t, err)
	errStr := err.Error()
	// Remove the first line of the error message, which contains the path to the schema file.
	if pos := strings.Index(errStr, "\n"); pos != -1 {
		errStr = errStr[pos+1:]
	}
	expectedStr := string(expectedData)
	expectedStr = strings.TrimSpace(expectedStr)
	require.Equal(t, expectedStr, errStr, errStr)
}

func TestDeprecated(t *testing.T) {
	t.Parallel()
	dirPath := filepath.FromSlash("../../testdata/jsonschema")

	testCases := []struct {
		name     string
		schema   string
		field    string
		expected bool
	}{
		{name: "message option", schema: "buf.protoschema.test.v1.DeprecatedTest.DeprecatedMessage.schema.json", expected: true},
		{name: "message without option", schema: "buf.protoschema.test.v1.DeprecatedTest.schema.json", expected: false},
		{name: "scalar field option", schema: "buf.protoschema.test.v1.DeprecatedTest.schema.json", field: "deprecated_string", expected: true},
		{name: "scalar field without option", schema: "buf.protoschema.test.v1.DeprecatedTest.schema.json", field: "active_string", expected: false},
		{name: "repeated field option", schema: "buf.protoschema.test.v1.DeprecatedTest.schema.json", field: "deprecated_repeated", expected: true},
		{name: "message field option", schema: "buf.protoschema.test.v1.DeprecatedTest.schema.json", field: "deprecated_message_field", expected: true},
		{name: "message field without option", schema: "buf.protoschema.test.v1.DeprecatedTest.schema.json", field: "message_field", expected: false},
		{name: "enum type option", schema: "buf.protoschema.test.v1.DeprecatedTest.schema.json", field: "deprecated_enum_field", expected: true},
		{name: "enum type without option", schema: "buf.protoschema.test.v1.DeprecatedTest.schema.json", field: "partly_deprecated_enum_field", expected: false},
		{name: "file option on message", schema: "buf.protoschema.test.v1.DeprecatedFileTest.schema.json", expected: true},
		{name: "file option reaches fields through the enum type", schema: "buf.protoschema.test.v1.DeprecatedFileTest.schema.json", field: "enum_field", expected: true},
		{name: "file option does not apply to fields", schema: "buf.protoschema.test.v1.DeprecatedFileTest.schema.json", field: "string_field", expected: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			schema := readSchema(t, filepath.Join(dirPath, testCase.schema))
			if testCase.field != "" {
				properties, ok := schema["properties"].(map[string]any)
				require.True(t, ok, "schema has no properties")
				schema, ok = properties[testCase.field].(map[string]any)
				require.True(t, ok, "no property %q", testCase.field)
			}
			deprecated, _ := schema["deprecated"].(bool)
			require.Equal(t, testCase.expected, deprecated)
		})
	}
}

// TestDeprecatedEnumValues verifies that deprecated enum values are split into
// their own schemas, since JSON Schema cannot annotate individual members of an
// enum array, and that doing so doesn't change which values are accepted.
func TestDeprecatedEnumValues(t *testing.T) {
	t.Parallel()
	schemaPath := filepath.FromSlash("../../testdata/jsonschema/buf.protoschema.test.v1.DeprecatedTest.schema.json")
	schema := readSchema(t, schemaPath)
	properties, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	field, ok := properties["partly_deprecated_enum_field"].(map[string]any)
	require.True(t, ok)
	anyOf, ok := field["anyOf"].([]any)
	require.True(t, ok)

	// Deprecated values each get their own schema, marked deprecated.
	deprecated := make(map[string]bool)
	for _, entry := range anyOf {
		branch, ok := entry.(map[string]any)
		require.True(t, ok)
		if constValue, ok := branch["const"].(string); ok {
			isDeprecated, _ := branch["deprecated"].(bool)
			deprecated[constValue] = isDeprecated
		}
	}
	require.Equal(t, map[string]bool{
		"PARTLY_DEPRECATED_ENUM_OLD":     true,
		"PARTLY_DEPRECATED_ENUM_ANCIENT": true,
	}, deprecated)

	// Deprecation is only an annotation: every declared value is still accepted.
	compiled, err := jsonschema.NewCompiler().Compile(schemaPath)
	require.NoError(t, err)
	for _, value := range []string{
		"PARTLY_DEPRECATED_ENUM_UNSPECIFIED",
		"PARTLY_DEPRECATED_ENUM_ACTIVE",
		"PARTLY_DEPRECATED_ENUM_OLD",
		"PARTLY_DEPRECATED_ENUM_ANCIENT",
	} {
		require.NoError(t, compiled.Validate(map[string]any{"partly_deprecated_enum_field": value}), value)
	}
	require.Error(t, compiled.Validate(map[string]any{"partly_deprecated_enum_field": "NOT_A_REAL_VALUE"}))
}

func readSchema(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var schema map[string]any
	require.NoError(t, json.Unmarshal(data, &schema))
	return schema
}
func TestGeneratorFileName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		opts []GeneratorOption
		want string
	}{
		{
			name: "proto",
			want: "example.v1.Order.schema.json",
		},
		{
			name: "proto-bundle",
			opts: []GeneratorOption{WithBundle()},
			want: "example.v1.Order.schema.bundle.json",
		},
		{
			name: "proto-strict",
			opts: []GeneratorOption{WithStrict()},
			want: "example.v1.Order.schema.strict.json",
		},
		{
			name: "proto-strict-bundle",
			opts: []GeneratorOption{WithStrict(), WithBundle()},
			want: "example.v1.Order.schema.strict.bundle.json",
		},
		{
			name: "json",
			opts: []GeneratorOption{WithJSONNames()},
			want: "example.v1.Order.jsonschema.json",
		},
		{
			name: "json-bundle",
			opts: []GeneratorOption{WithJSONNames(), WithBundle()},
			want: "example.v1.Order.jsonschema.bundle.json",
		},
		{
			name: "json-strict",
			opts: []GeneratorOption{WithJSONNames(), WithStrict()},
			want: "example.v1.Order.jsonschema.strict.json",
		},
		{
			name: "json-strict-bundle",
			opts: []GeneratorOption{WithJSONNames(), WithStrict(), WithBundle()},
			want: "example.v1.Order.jsonschema.strict.bundle.json",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gen := NewGenerator(tc.opts...)
			require.Equal(t, tc.want, gen.FileName("example.v1.Order"))
		})
	}
}

func compileGeneratedSchema(t *testing.T, gen *Generator, target protoreflect.FullName) *jsonschema.Schema {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	for name, schema := range gen.Generate() {
		raw, err := json.Marshal(schema)
		require.NoError(t, err)
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		require.NoError(t, err)
		require.NoError(t, compiler.AddResource(gen.FileName(name), doc))
	}
	compiled, err := compiler.Compile(gen.FileName(target))
	require.NoError(t, err)
	return compiled
}

func TestOmitID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		baseOpts []GeneratorOption
	}{
		{
			name:     "bundled schema omits $id and keeps $ref",
			baseOpts: []GeneratorOption{WithStrict(), WithBundle()},
		},
		{
			name:     "non-bundled schema omits $id and resolves cross-file $ref",
			baseOpts: []GeneratorOption{WithStrict()},
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			desc := (&testv1.Product{}).ProtoReflect().Descriptor()

			baseline := NewGenerator(testCase.baseOpts...)
			require.NoError(t, baseline.Add(desc))
			wantAll := baseline.Generate()

			omitted := NewGenerator(append(slices.Clone(testCase.baseOpts), WithOmitID())...)
			require.NoError(t, omitted.Add(desc))
			gotAll := omitted.Generate()

			require.Len(t, gotAll, len(wantAll))
			for name, want := range wantAll {
				require.Equal(t, baseline.FileName(name), omitted.FileName(name))
				got, ok := gotAll[name]
				require.True(t, ok, name)
				require.Contains(t, want, "$id", name)
				delete(want, "$id")
				require.Equal(t, want, got, name)
			}

			compiled := compileGeneratedSchema(t, omitted, desc.FullName())
			require.NoError(t, compiled.Validate(map[string]any{
				"product_id":   1,
				"product_name": "apple",
				"price":        1.5,
				"location":     map[string]any{"lat": 37.7, "long": -122.4},
			}))
			err := compiled.Validate(map[string]any{
				"product_id":   1,
				"product_name": "apple",
				"price":        1.5,
				"location":     map[string]any{"lat": 91.0, "long": -122.4},
			})
			require.ErrorContains(t, err, "/location/lat")
		})
	}
}

func TestInlineBundleRoot(t *testing.T) {
	t.Parallel()

	t.Run("flat message omits $defs and keeps $id", func(t *testing.T) {
		t.Parallel()
		desc := (&testv1.Product_Location{}).ProtoReflect().Descriptor()
		gen := NewGenerator(WithStrict(), WithBundle(), WithInlineBundleRoot())
		require.NoError(t, gen.Add(desc))

		got := gen.Generate()[desc.FullName()]
		require.Equal(t, "buf.protoschema.test.v1.Product.Location.schema.strict.bundle.json", gen.FileName(desc.FullName()))
		require.Equal(t, "buf.protoschema.test.v1.Product.Location.schema.strict.bundle.json", got["$id"])
		require.Equal(t, "object", got["type"])
		require.NotContains(t, got, "$ref")
		require.NotContains(t, got, "$defs")
		compiled := compileGeneratedSchema(t, gen, desc.FullName())
		require.NoError(t, compiled.Validate(map[string]any{"lat": 37.7, "long": -122.4}))
		require.Error(t, compiled.Validate(map[string]any{"lat": 91.0, "long": -122.4}))
	})

	t.Run("referenced message stays in $defs", func(t *testing.T) {
		t.Parallel()
		desc := (&testv1.Product{}).ProtoReflect().Descriptor()
		gen := NewGenerator(WithStrict(), WithBundle(), WithInlineBundleRoot())
		require.NoError(t, gen.Add(desc))

		got := gen.Generate()[desc.FullName()]
		require.Equal(t, "buf.protoschema.test.v1.Product.schema.strict.bundle.json", gen.FileName(desc.FullName()))
		require.Equal(t, "buf.protoschema.test.v1.Product.schema.strict.bundle.json", got["$id"])
		require.Equal(t, "object", got["type"])
		require.NotContains(t, got, "$ref")
		defs, ok := got["$defs"].(map[string]any)
		require.True(t, ok)
		require.Contains(t, defs, "buf.protoschema.test.v1.Product.Location.schema.strict.json")
		require.NotContains(t, defs, "buf.protoschema.test.v1.Product.schema.strict.json")
		compiled := compileGeneratedSchema(t, gen, desc.FullName())
		require.NoError(t, compiled.Validate(map[string]any{
			"product_id":   1,
			"product_name": "apple",
			"price":        1.5,
			"location":     map[string]any{"lat": 37.7, "long": -122.4},
		}))
		require.Error(t, compiled.Validate(map[string]any{
			"product_id":   1,
			"product_name": "apple",
			"price":        1.5,
			"location":     map[string]any{"lat": 91.0, "long": -122.4},
		}))
	})

	t.Run("recursive message resolves self reference", func(t *testing.T) {
		t.Parallel()
		desc := (&proto3.NestedTestAllTypes{}).ProtoReflect().Descriptor()
		gen := NewGenerator(WithStrict(), WithBundle(), WithInlineBundleRoot())
		require.NoError(t, gen.Add(desc))

		got := gen.Generate()[desc.FullName()]
		require.Equal(t, "object", got["type"])
		require.NotContains(t, got, "$ref")
		defs, ok := got["$defs"].(map[string]any)
		require.True(t, ok)
		require.Contains(t, defs, "bufext.cel.expr.conformance.proto3.NestedTestAllTypes.schema.strict.json")
		compiled := compileGeneratedSchema(t, gen, desc.FullName())
		require.NoError(t, compiled.Validate(map[string]any{
			"child": map[string]any{
				"child": map[string]any{},
			},
		}))
		require.Error(t, compiled.Validate(map[string]any{
			"child": map[string]any{
				"child": map[string]any{"unknown": 1},
			},
		}))
	})

	t.Run("well-known type preserves ProtoJSON root type", func(t *testing.T) {
		t.Parallel()
		desc := (&timestamppb.Timestamp{}).ProtoReflect().Descriptor()
		gen := NewGenerator(WithStrict(), WithBundle(), WithInlineBundleRoot())
		require.NoError(t, gen.Add(desc))

		got := gen.Generate()[desc.FullName()]
		require.Equal(t, "google.protobuf.Timestamp.schema.strict.bundle.json", gen.FileName(desc.FullName()))
		require.Equal(t, "string", got["type"])
		require.NotContains(t, got, "$ref")
		require.NotContains(t, got, "$defs")
		compiled := compileGeneratedSchema(t, gen, desc.FullName())
		require.NoError(t, compiled.Validate("2026-01-02T03:04:05Z"))
		require.Error(t, compiled.Validate(123))
	})

	t.Run("without WithBundle matches non-bundled output", func(t *testing.T) {
		t.Parallel()
		desc := (&testv1.Product{}).ProtoReflect().Descriptor()
		baseline := NewGenerator(WithStrict())
		require.NoError(t, baseline.Add(desc))
		withInline := NewGenerator(WithStrict(), WithInlineBundleRoot())
		require.NoError(t, withInline.Add(desc))

		require.Equal(t, baseline.Generate(), withInline.Generate())
	})

	t.Run("JSON names option and option order independence", func(t *testing.T) {
		t.Parallel()
		desc := (&testv1.Product{}).ProtoReflect().Descriptor()
		genA := NewGenerator(WithJSONNames(), WithBundle(), WithInlineBundleRoot(), WithOmitID())
		genB := NewGenerator(WithOmitID(), WithInlineBundleRoot(), WithBundle(), WithJSONNames())
		require.NoError(t, genA.Add(desc))
		require.NoError(t, genB.Add(desc))

		gotA := genA.Generate()[desc.FullName()]
		gotB := genB.Generate()[desc.FullName()]
		require.Equal(t, gotA, gotB)
		require.Equal(t, "buf.protoschema.test.v1.Product.jsonschema.bundle.json", genA.FileName(desc.FullName()))
		require.NotContains(t, gotA, "$id")
		require.NotContains(t, gotA, "$ref")
		properties, ok := gotA["properties"].(map[string]any)
		require.True(t, ok)
		require.Contains(t, properties, "productName")
	})

	t.Run("adding parent and child does not leak $id or $defs into child", func(t *testing.T) {
		t.Parallel()
		parentDesc := (&testv1.Product{}).ProtoReflect().Descriptor()
		childDesc := (&testv1.Product_Location{}).ProtoReflect().Descriptor()
		gen := NewGenerator(WithStrict(), WithBundle(), WithInlineBundleRoot())
		require.NoError(t, gen.Add(parentDesc))
		require.NoError(t, gen.Add(childDesc))

		generated := gen.Generate()
		parent := generated[parentDesc.FullName()]
		child := generated[childDesc.FullName()]
		defs, ok := parent["$defs"].(map[string]any)
		require.True(t, ok)
		childDef, ok := defs["buf.protoschema.test.v1.Product.Location.schema.strict.json"].(map[string]any)
		require.True(t, ok)
		require.NotContains(t, childDef, "$id")
		require.NotContains(t, childDef, "$defs")
		require.Equal(t, "buf.protoschema.test.v1.Product.Location.schema.strict.bundle.json", child["$id"])
		require.NotContains(t, child, "$defs")
	})
}
