package config

import (
	"bytes"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"

	timertabschema "github.com/ginden/timertab/schema"
)

const DefaultTemplate = `$schema: "` + timertabschema.V1URL + `"
version: 1
jobs:
  - name: "example"
    when: "@daily"
    run: |-
      echo 'string run values use /bin/sh -lc'
      echo 'use run: ["/usr/bin/env", "bash", "-lc", "echo ok"] for direct argv mode'
`

func LoadFromFile(path string) (*File, error) {
	buf, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	return LoadFromBytes(buf)
}

func LoadFromBytes(buf []byte) (*File, error) {
	var raw any
	rawDecoder := yaml.NewDecoder(bytes.NewReader(buf))
	if err := rawDecoder.Decode(&raw); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}
	var trailing any
	if err := rawDecoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("parse yaml: %w", err)
		}
		return nil, fmt.Errorf("config must contain exactly one YAML document")
	}

	if err := validateConfigSchema(raw); err != nil {
		return nil, err
	}

	var f File
	decoder := yaml.NewDecoder(bytes.NewReader(buf))
	decoder.KnownFields(true)
	if err := decoder.Decode(&f); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}

	if err := f.Validate(); err != nil {
		return nil, err
	}

	return &f, nil
}

func (f *File) MarshalYAML() ([]byte, error) {
	out, err := yaml.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("marshal yaml: %w", err)
	}
	return out, nil
}
