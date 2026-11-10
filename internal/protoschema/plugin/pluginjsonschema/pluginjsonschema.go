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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bufbuild/protoplugin"
	"github.com/bufbuild/protoschema-plugins/internal/protoschema/jsonschema"
	"google.golang.org/protobuf/types/descriptorpb"
)

// Handle implements protoplugin.Handler and is the main entry point for the plugin.
func Handle(
	_ context.Context,
	_ protoplugin.PluginEnv,
	responseWriter protoplugin.ResponseWriter,
	request protoplugin.Request,
) error {
	fileDescriptors, err := request.FileDescriptorsToGenerate()
	if err != nil {
		return err
	}

	// Parse the parameters from the request.
	opts, err := parseOptions(request.Parameter())
	if err != nil {
		return err
	}

	gens := make([]*jsonschema.Generator, len(opts))
	for i, opt := range opts {
		gens[i] = jsonschema.NewGenerator(opt...)
	}

	// Generate the JSON schema for each message descriptor.
	for _, fileDescriptor := range fileDescriptors {
		for i := range fileDescriptor.Messages().Len() {
			messageDescriptor := fileDescriptor.Messages().Get(i)
			for _, gen := range gens {
				if err := gen.Add(messageDescriptor); err != nil {
					return err
				}
			}
		}
	}

	for _, gen := range gens {
		if err := writeFiles(responseWriter, gen); err != nil {
			return err
		}
	}

	responseWriter.SetFeatureProto3Optional()
	responseWriter.SetFeatureSupportsEditions(descriptorpb.Edition_EDITION_2023, descriptorpb.Edition_EDITION_2023)
	return nil
}

func writeFiles(
	responseWriter protoplugin.ResponseWriter,
	gen *jsonschema.Generator,
) error {
	for name, entry := range gen.Generate() {
		data, err := json.MarshalIndent(entry, "", "  ")
		if err != nil {
			return err
		}
		responseWriter.AddFile(
			gen.FileName(name),
			string(data)+"\n",
		)
	}
	return nil
}

func parseOptions(param string) ([][]jsonschema.GeneratorOption, error) {
	var baseOpts []jsonschema.GeneratorOption
	var omitID bool
	var inlineBundleRoot bool

	targets := make(map[string]struct{})
	if param != "" { // nolint:nestif
		// Params are in the form of "key1=value1,key2=value2"
		for param := range strings.SplitSeq(param, ",") {
			// Split the param into key and value.
			key, value, ok := strings.Cut(param, "=")
			if !ok {
				return nil, fmt.Errorf("invalid parameter %q, expected key=value", param)
			}
			key = strings.TrimSpace(key)
			value = strings.TrimSpace(value)
			switch key {
			case "additional_properties":
				if value, err := parseBoolean(value); err != nil {
					return nil, err
				} else if value {
					baseOpts = append(baseOpts, jsonschema.WithAdditionalProperties())
				}
			case "omit_id":
				value, err := parseBoolean(value)
				if err != nil {
					return nil, err
				}
				omitID = value
			case "inline_bundle_root":
				value, err := parseBoolean(value)
				if err != nil {
					return nil, err
				}
				inlineBundleRoot = value
			case "target":
				// Targets are delimited by '+', e.g. "proto+json".
				targetsList := strings.Split(value, "+")
				for _, target := range targetsList {
					targets[strings.ToLower(strings.TrimSpace(target))] = struct{}{}
				}
			default:
				return nil, fmt.Errorf("unknown parameter %q", param)
			}
		}
	}
	if omitID {
		baseOpts = append(baseOpts, jsonschema.WithOmitID())
	}
	return generateOptions(baseOpts, targets, inlineBundleRoot)
}

var errInlineBundleRootRequiresBundle = errors.New("inline_bundle_root requires a bundle target")

var allTargets = map[string]struct{}{
	"proto":               {},
	"proto-bundle":        {},
	"proto-strict":        {},
	"proto-strict-bundle": {},
	"json":                {},
	"json-bundle":         {},
	"json-strict":         {},
	"json-strict-bundle":  {},
}

func generateOptions(baseOpts []jsonschema.GeneratorOption, targets map[string]struct{}, inlineBundleRoot bool) ([][]jsonschema.GeneratorOption, error) {
	if _, ok := targets["all"]; ok || len(targets) == 0 {
		targets = allTargets
	}

	var result [][]jsonschema.GeneratorOption
	var bundled bool
	appendOpts := func(opts ...jsonschema.GeneratorOption) {
		result = append(result, append(slices.Clone(baseOpts), opts...))
	}
	appendBundleOpts := func(opts ...jsonschema.GeneratorOption) {
		bundled = true
		opts = append(opts, jsonschema.WithBundle())
		if inlineBundleRoot {
			opts = append(opts, jsonschema.WithInlineBundleRoot())
		}
		appendOpts(opts...)
	}
	for target := range targets {
		switch target {
		case "proto":
			appendOpts()
		case "proto-bundle":
			appendBundleOpts()
		case "proto-strict":
			appendOpts(jsonschema.WithStrict())
		case "proto-strict-bundle":
			appendBundleOpts(jsonschema.WithStrict())
		case "json":
			appendOpts(jsonschema.WithJSONNames())
		case "json-bundle":
			appendBundleOpts(jsonschema.WithJSONNames())
		case "json-strict":
			appendOpts(jsonschema.WithJSONNames(), jsonschema.WithStrict())
		case "json-strict-bundle":
			appendBundleOpts(jsonschema.WithJSONNames(), jsonschema.WithStrict())
		default:
			return nil, fmt.Errorf("unknown target %q", target)
		}
	}
	if inlineBundleRoot && !bundled {
		return nil, errInlineBundleRootRequiresBundle
	}
	return result, nil
}

func parseBoolean(value string) (bool, error) {
	switch value {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean value %q, expected true or false", value)
	}
}
