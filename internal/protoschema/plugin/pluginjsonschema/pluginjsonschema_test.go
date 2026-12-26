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

package pluginjsonschema

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bufbuild/buf/private/bufpkg/bufimage"
	imagev1 "github.com/bufbuild/buf/private/gen/proto/go/buf/alpha/image/v1"
	"github.com/bufbuild/buf/private/pkg/protoencoding"
	"github.com/bufbuild/protoplugin"
	_ "github.com/bufbuild/protoschema-plugins/internal/gen/proto/buf/protoschema/test/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/pluginpb"
)

func TestJSONSchemaHandler(t *testing.T) {
	t.Parallel()

	goldenPath := filepath.FromSlash("../../../testdata/jsonschema")
	response := runHandler(t, "")
	require.Equal(t, gatherGoldenFiles(t, goldenPath), fileNames(response))

	for _, file := range response.GetFile() {
		t.Run(file.GetName(), func(t *testing.T) {
			t.Parallel()
			filename := path.Join(goldenPath, file.GetName())
			want, err := os.ReadFile(filename)
			require.NoError(t, err)
			require.Equal(t, string(want), file.GetContent())
		})
	}
}

func TestJSONSchemaHandlerOmitID(t *testing.T) {
	t.Parallel()

	baseline := fileContents(runHandler(t, "target=proto+proto-strict-bundle"))
	require.NotEmpty(t, baseline)

	t.Run("omit_id=true strips only $id from bundled and non-bundled files", func(t *testing.T) {
		t.Parallel()
		omitted := fileContents(runHandler(t, "target=proto+proto-strict-bundle,omit_id=true"))
		require.Len(t, omitted, len(baseline))

		for name, baseContent := range baseline {
			omittedContent, ok := omitted[name]
			require.True(t, ok, name)

			var want, got map[string]any
			require.NoError(t, json.Unmarshal([]byte(baseContent), &want), name)
			require.NoError(t, json.Unmarshal([]byte(omittedContent), &got), name)
			require.Contains(t, want, "$id", name)
			delete(want, "$id")
			require.Equal(t, want, got, name)
		}
	})

	t.Run("omit_id=false matches baseline", func(t *testing.T) {
		t.Parallel()
		kept := fileContents(runHandler(t, "target=proto+proto-strict-bundle,omit_id=false"))
		require.Equal(t, baseline, kept)
	})

	t.Run("later omit_id=false overrides earlier omit_id=true", func(t *testing.T) {
		t.Parallel()
		overridden := fileContents(runHandler(t, "target=proto+proto-strict-bundle,omit_id=true,omit_id=false"))
		require.Equal(t, baseline, overridden)
	})
}

func TestParseOptionsOmitIDInvalidBoolean(t *testing.T) {
	t.Parallel()

	_, err := parseOptions("omit_id=invalid")
	require.EqualError(t, err, `invalid boolean value "invalid", expected true or false`)
}

func TestJSONSchemaHandlerInlineBundleRoot(t *testing.T) {
	t.Parallel()

	bundled := fileContents(runHandler(t, "target=proto-strict-bundle"))
	require.NotEmpty(t, bundled)

	t.Run("inline_bundle_root=true inlines root and keeps $id", func(t *testing.T) {
		t.Parallel()
		inlined := fileContents(runHandler(t, "target=proto-strict-bundle,inline_bundle_root=true"))
		require.Len(t, inlined, len(bundled))

		for name, content := range inlined {
			require.Contains(t, bundled, name)
			var schema map[string]any
			require.NoError(t, json.Unmarshal([]byte(content), &schema), name)
			require.Equal(t, "object", schema["type"], name)
			require.Equal(t, name, schema["$id"], name)
			require.NotContains(t, schema, "$ref", name)
		}
	})

	t.Run("inline_bundle_root=true with omit_id=true omits $id", func(t *testing.T) {
		t.Parallel()
		omitted := fileContents(runHandler(t, "target=proto-strict-bundle,inline_bundle_root=true,omit_id=true"))
		require.Len(t, omitted, len(bundled))

		for name, content := range omitted {
			require.Contains(t, bundled, name)
			var schema map[string]any
			require.NoError(t, json.Unmarshal([]byte(content), &schema), name)
			require.Equal(t, "object", schema["type"], name)
			require.NotContains(t, schema, "$id", name)
			require.NotContains(t, schema, "$ref", name)
		}
	})

	t.Run("inline_bundle_root=false matches baseline", func(t *testing.T) {
		t.Parallel()
		kept := fileContents(runHandler(t, "target=proto-strict-bundle,inline_bundle_root=false"))
		require.Equal(t, bundled, kept)
	})

	t.Run("later inline_bundle_root=false overrides earlier true", func(t *testing.T) {
		t.Parallel()
		overridden := fileContents(runHandler(t, "target=proto-strict-bundle,inline_bundle_root=true,inline_bundle_root=false"))
		require.Equal(t, bundled, overridden)
	})

	t.Run("mixed targets inline only bundle files", func(t *testing.T) {
		t.Parallel()
		baseline := fileContents(runHandler(t, "target=proto-strict+proto-strict-bundle"))
		mixed := fileContents(runHandler(t, "target=proto-strict+proto-strict-bundle,inline_bundle_root=true"))
		require.Len(t, mixed, len(baseline))

		for name, baseContent := range baseline {
			mixedContent, ok := mixed[name]
			require.True(t, ok, name)
			if !strings.HasSuffix(name, ".bundle.json") {
				require.Equal(t, baseContent, mixedContent, name)
				continue
			}
			var schema map[string]any
			require.NoError(t, json.Unmarshal([]byte(mixedContent), &schema), name)
			require.Equal(t, "object", schema["type"], name)
			require.Equal(t, name, schema["$id"], name)
			require.NotContains(t, schema, "$ref", name)
		}
	})
}

func TestParseOptionsInlineBundleRoot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		param     string
		wantCount int
		wantErrIs error
		wantErr   string
	}{
		{
			name:      "non-bundle target with true returns error",
			param:     "target=proto-strict,inline_bundle_root=true",
			wantErrIs: errInlineBundleRootRequiresBundle,
		},
		{
			name:      "non-bundle target with false succeeds",
			param:     "target=proto-strict,inline_bundle_root=false",
			wantCount: 1,
		},
		{
			name:      "later false overrides earlier true on non-bundle target",
			param:     "target=proto-strict,inline_bundle_root=true,inline_bundle_root=false",
			wantCount: 1,
		},
		{
			name:      "default targets include bundles",
			param:     "inline_bundle_root=true",
			wantCount: len(allTargets),
		},
		{
			name:      "all targets include bundles",
			param:     "target=all,inline_bundle_root=true",
			wantCount: len(allTargets),
		},
		{
			name:      "mixed targets with a bundle succeed",
			param:     "target=proto-strict+proto-strict-bundle,inline_bundle_root=true",
			wantCount: 2,
		},
		{
			name:    "invalid boolean returns error",
			param:   "target=proto-strict-bundle,inline_bundle_root=invalid",
			wantErr: `invalid boolean value "invalid", expected true or false`,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			opts, err := parseOptions(testCase.param)
			switch {
			case testCase.wantErrIs != nil:
				require.ErrorIs(t, err, testCase.wantErrIs)
			case testCase.wantErr != "":
				require.EqualError(t, err, testCase.wantErr)
			default:
				require.NoError(t, err)
				require.Len(t, opts, testCase.wantCount)
			}
		})
	}
}

// runHandler runs the plugin on the test image with the given parameter.
func runHandler(t *testing.T, parameter string) *pluginpb.CodeGeneratorResponse {
	t.Helper()

	inputImage := filepath.FromSlash("../../../testdata/codegenrequest/input.json")

	by, err := os.ReadFile(inputImage)
	require.NoError(t, err)
	protoImage := new(imagev1.Image)
	err = protojson.Unmarshal(by, protoImage)
	require.NoError(t, err)
	image, err := bufimage.NewImageForProto(protoImage)
	require.NoError(t, err)
	codeGeneratorRequest, err := bufimage.ImageToCodeGeneratorRequest(image, parameter, nil, false, false)
	require.NoError(t, err)

	request, err := protoencoding.NewWireMarshaler().Marshal(codeGeneratorRequest)
	require.NoError(t, err)
	stdin := bytes.NewReader(request)
	stdout := bytes.NewBuffer(nil)
	stderr := bytes.NewBuffer(nil)
	err = protoplugin.Run(
		t.Context(),
		protoplugin.Env{
			Stdin:  stdin,
			Stdout: stdout,
			Stderr: stderr,
		},
		protoplugin.HandlerFunc(Handle),
	)
	require.NoError(t, err)
	require.Empty(t, stderr.String())

	response := new(pluginpb.CodeGeneratorResponse)
	err = protoencoding.NewWireUnmarshaler(nil).Unmarshal(stdout.Bytes(), response)
	require.NoError(t, err)
	require.Empty(t, response.GetError())
	return response
}

func fileNames(response *pluginpb.CodeGeneratorResponse) []string {
	names := make([]string, 0, len(response.GetFile()))
	for _, file := range response.GetFile() {
		names = append(names, file.GetName())
	}
	slices.Sort(names)
	return names
}

func fileContents(response *pluginpb.CodeGeneratorResponse) map[string]string {
	contents := make(map[string]string, len(response.GetFile()))
	for _, file := range response.GetFile() {
		contents[file.GetName()] = file.GetContent()
	}
	return contents
}

func gatherGoldenFiles(t *testing.T, dir string) []string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var files []string
	for _, entry := range entries {
		if path.Ext(entry.Name()) == ".json" {
			files = append(files, entry.Name())
		}
	}
	slices.Sort(files)
	return files
}
