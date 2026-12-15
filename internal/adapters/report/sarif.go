/*
 * @file sarif.go
 * @brief SARIF 2.1.0 reporter for GitHub Code Scanning: rules with CWE tags, precision and security severity, and
 * results with regions.
 * @author Santiago Caicedo
 */

package report

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/santyxswc/sink-php/internal/app"
	"github.com/santyxswc/sink-php/internal/domain"
)

const (
	sarifVersion = "2.1.0"
	sarifSchema  = "https://json.schemastore.org/sarif-2.1.0.json"
	toolName     = "sink-php"
	toolURI      = "https://github.com/santyxswc/sink-php"
)

// SARIF writes findings as a SARIF 2.1.0 log, the format GitHub Code
// Scanning ingests.
type SARIF struct {
	ToolVersion string
}

var _ app.Reporter = SARIF{}

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool       sarifTool     `json:"tool"`
	ColumnKind string        `json:"columnKind"`
	Results    []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	Version        string      `json:"version,omitempty"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID                   string              `json:"id"`
	Name                 string              `json:"name"`
	ShortDescription     sarifText           `json:"shortDescription"`
	FullDescription      sarifText           `json:"fullDescription"`
	Help                 sarifHelp           `json:"help"`
	DefaultConfiguration sarifConfiguration  `json:"defaultConfiguration"`
	Properties           sarifRuleProperties `json:"properties"`
}

type sarifText struct {
	Text string `json:"text"`
}

type sarifHelp struct {
	Text     string `json:"text"`
	Markdown string `json:"markdown"`
}

type sarifConfiguration struct {
	Level string `json:"level"`
}

type sarifRuleProperties struct {
	Tags             []string `json:"tags"`
	Precision        string   `json:"precision,omitempty"`
	SecuritySeverity string   `json:"security-severity,omitempty"`
}

type sarifResult struct {
	RuleID    string          `json:"ruleId"`
	RuleIndex int             `json:"ruleIndex"`
	Level     string          `json:"level"`
	Message   sarifText       `json:"message"`
	Locations []sarifLocation `json:"locations"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
	Region           sarifRegion           `json:"region"`
}

type sarifArtifactLocation struct {
	URI string `json:"uri"`
}

type sarifRegion struct {
	StartLine   int `json:"startLine"`
	StartColumn int `json:"startColumn"`
	EndLine     int `json:"endLine"`
	EndColumn   int `json:"endColumn"`
}

// Report writes the SARIF log. Output is deterministic for a given result.
func (s SARIF) Report(w io.Writer, r app.Result) error {
	run := sarifRun{
		Tool: sarifTool{Driver: sarifDriver{
			Name:           toolName,
			Version:        s.ToolVersion,
			InformationURI: toolURI,
			Rules:          make([]sarifRule, 0, len(r.Rules)),
		}},
		// Positions in the domain count code points; see domain.Position.
		ColumnKind: "unicodeCodePoints",
		Results:    make([]sarifResult, 0, len(r.Findings)),
	}

	ruleIndex := make(map[string]int, len(r.Rules))
	ruleLevel := make(map[string]domain.Level, len(r.Rules))
	for i, rule := range r.Rules {
		ruleIndex[rule.ID] = i
		ruleLevel[rule.ID] = rule.Level
		run.Tool.Driver.Rules = append(run.Tool.Driver.Rules, sarifRule{
			ID:                   rule.ID,
			Name:                 rule.Name,
			ShortDescription:     sarifText{Text: rule.ShortDescription},
			FullDescription:      sarifText{Text: rule.FullDescription},
			Help:                 sarifHelp{Text: rule.Help, Markdown: rule.Help},
			DefaultConfiguration: sarifConfiguration{Level: string(rule.Level)},
			Properties: sarifRuleProperties{
				Tags:             []string{"security", fmt.Sprintf("external/cwe/cwe-%d", rule.CWE)},
				Precision:        rule.Precision,
				SecuritySeverity: rule.SecuritySeverity,
			},
		})
	}

	for _, f := range r.Findings {
		index, ok := ruleIndex[f.RuleID]
		if !ok {
			return fmt.Errorf("finding refers to unknown rule %q", f.RuleID)
		}
		run.Results = append(run.Results, sarifResult{
			RuleID:    f.RuleID,
			RuleIndex: index,
			Level:     string(ruleLevel[f.RuleID]),
			Message:   sarifText{Text: f.Message},
			Locations: []sarifLocation{{PhysicalLocation: sarifPhysicalLocation{
				ArtifactLocation: sarifArtifactLocation{URI: pathToURI(f.Location.Path)},
				Region: sarifRegion{
					StartLine:   f.Location.Start.Line,
					StartColumn: f.Location.Start.Column,
					EndLine:     f.Location.End.Line,
					EndColumn:   f.Location.End.Column,
				},
			}}},
		})
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(sarifLog{Schema: sarifSchema, Version: sarifVersion, Runs: []sarifRun{run}})
}

// pathToURI turns a slash-separated path into a URI reference, escaping each
// segment. A relative path stays relative, which is what Code Scanning needs
// to match files in the repository.
func pathToURI(path string) string {
	path = strings.TrimPrefix(path, "./")
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	uri := strings.Join(segments, "/")
	if strings.HasPrefix(uri, "/") {
		return "file://" + uri
	}
	return uri
}
