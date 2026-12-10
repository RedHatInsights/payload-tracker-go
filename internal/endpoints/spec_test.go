package endpoints_test

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/onsi/ginkgo"
	"github.com/onsi/ginkgo/extensions/table"
	. "github.com/onsi/gomega"
	yaml "go.yaml.in/yaml/v3"

	"github.com/redhatinsights/payload-tracker-go/internal/endpoints"
)

// specEnum holds the raw enum values of a schema. Enums may hold non-string
// values (e.g. the integer verbosity enum), so entries are decoded loosely and
// only converted to strings where the caller requires it.
type specEnum []any

func (e specEnum) strings(file, path string) []string {
	values := make([]string, 0, len(e))
	for _, v := range e {
		s, ok := v.(string)
		if !ok {
			ginkgo.Fail("non-string entry in sort_by enum for " + path + " in " + file)
		}
		values = append(values, s)
	}
	return values
}

type specParam struct {
	Name   string `json:"name" yaml:"name"`
	In     string `json:"in" yaml:"in"`
	Schema struct {
		Enum specEnum `json:"enum" yaml:"enum"`
	} `json:"schema" yaml:"schema"`
}

type specOperation struct {
	Parameters []specParam `json:"parameters" yaml:"parameters"`
}

type specPathItem struct {
	Parameters []specParam    `json:"parameters" yaml:"parameters"`
	Get        *specOperation `json:"get" yaml:"get"`
}

type specDoc struct {
	Paths map[string]specPathItem `json:"paths" yaml:"paths"`
}

func loadSpec(file string) *specDoc {
	data, err := os.ReadFile(file)
	Expect(err).NotTo(HaveOccurred(), "reading spec file %s", file)

	spec := &specDoc{}
	switch filepath.Ext(file) {
	case ".yaml":
		err = yaml.Unmarshal(data, spec)
	case ".json":
		err = json.Unmarshal(data, spec)
	default:
		ginkgo.Fail("unsupported spec file extension: " + file)
	}
	Expect(err).NotTo(HaveOccurred(), "parsing spec file %s", file)
	return spec
}

// sortByEnum collects the sort_by enum from both the path-level and
// operation-level parameters of the given path. Missing path, parameter or
// enum are all failures, so a renamed parameter cannot make the test pass
// vacuously.
func sortByEnum(spec *specDoc, file, path string) []string {
	item, ok := spec.Paths[path]
	Expect(ok).To(BeTrue(), "path %s not found in %s", path, file)

	params := item.Parameters
	if item.Get != nil {
		params = append(params, item.Get.Parameters...)
	}

	for _, p := range params {
		if p.Name == "sort_by" {
			Expect(p.Schema.Enum).NotTo(BeEmpty(),
				"sort_by enum is empty for %s in %s", path, file)
			return p.Schema.Enum.strings(file, path)
		}
	}

	ginkgo.Fail("no sort_by parameter found for " + path + " in " + file)
	return nil
}

var _ = ginkgo.Describe("OpenAPI sort_by allowlists", func() {
	type specCase struct {
		file    string
		path    string
		valid   []string
		varName string
	}

	table.DescribeTable("matches Go allowlists",
		func(c specCase) {
			spec := loadSpec(c.file)
			enum := sortByEnum(spec, c.file, c.path)
			Expect(enum).To(ConsistOf(c.valid),
				"%s: sort_by enum for %s does not match %s in internal/endpoints/utils.go",
				c.file, c.path, c.varName)
		},
		table.Entry("/payloads in api.spec.yaml", specCase{"../../api/api.spec.yaml", "/payloads", endpoints.ValidAllSortBy, "validAllSortBy"}),
		table.Entry("/payloads/{request_id} in api.spec.yaml", specCase{"../../api/api.spec.yaml", "/payloads/{request_id}", endpoints.ValidIDSortBy, "validIDSortBy"}),
		table.Entry("/statuses in api.spec.yaml", specCase{"../../api/api.spec.yaml", "/statuses", endpoints.ValidStatusesSortBy, "validStatusesSortBy"}),
		table.Entry("/payloads in api.spec.json", specCase{"../../api/api.spec.json", "/payloads", endpoints.ValidAllSortBy, "validAllSortBy"}),
		table.Entry("/payloads/{request_id} in api.spec.json", specCase{"../../api/api.spec.json", "/payloads/{request_id}", endpoints.ValidIDSortBy, "validIDSortBy"}),
		table.Entry("/statuses in api.spec.json", specCase{"../../api/api.spec.json", "/statuses", endpoints.ValidStatusesSortBy, "validStatusesSortBy"}),
	)
})
