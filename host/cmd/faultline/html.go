package main

import (
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"os"
	"path/filepath"

	"faultline/internal/evidence"
)

//go:embed acceptance.html
var htmlSource string

var reportTemplate = template.Must(template.New("report").Funcs(template.FuncMap{
	"ms": func(ns *uint64) string {
		if ns == nil {
			return "Unavailable"
		}
		return fmt.Sprintf("%.3f", float64(*ns)/1e6)
	},
	"distribution": func(d *evidence.Latency) string {
		if d == nil {
			return "Unavailable"
		}
		return fmt.Sprintf("%d · %.3f / %.3f / %.3f", d.Samples, float64(d.P50NS)/1e6, float64(d.P95NS)/1e6, float64(d.MaxNS)/1e6)
	},
}).Parse(htmlSource))

func (r *campaignReport) writeHTML(dir string) error {
	file, err := os.CreateTemp(dir, ".faultline-html-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(reportTemplate.Execute(file, r), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "acceptance.html"))
}
