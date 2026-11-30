package knowledge

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// parseImportFile converts CSV or JSON files into KnowledgeItem objects
func (e *KnowledgeEngine) parseImportFile(filePath string, ext string) ([]KnowledgeItem, error) {
	fileData, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	if ext == ".json" {
		var items []KnowledgeItem
		err := json.Unmarshal(fileData, &items)
		return items, err
	}

	// Parse CSV or delimited text
	r := csv.NewReader(strings.NewReader(string(fileData)))
	r.FieldsPerRecord = -1

	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 {
		return nil, fmt.Errorf("invalid CSV or empty content")
	}

	header := rows[0]
	colIdx := map[string]int{
		"symptom":     -1,
		"root_cause":  -1,
		"remediation": -1,
		"keywords":    -1,
		"category":    -1,
	}

	for idx, colName := range header {
		cleanCol := strings.ToLower(strings.TrimSpace(colName))
		if strings.Contains(cleanCol, "gejala") || strings.Contains(cleanCol, "symptom") || strings.Contains(cleanCol, "issue") || strings.Contains(cleanCol, "masalah") {
			colIdx["symptom"] = idx
		} else if strings.Contains(cleanCol, "penyebab") || strings.Contains(cleanCol, "cause") || strings.Contains(cleanCol, "akar") {
			colIdx["root_cause"] = idx
		} else if strings.Contains(cleanCol, "solusi") || strings.Contains(cleanCol, "penanganan") || strings.Contains(cleanCol, "step") || strings.Contains(cleanCol, "remediation") {
			colIdx["remediation"] = idx
		} else if strings.Contains(cleanCol, "kata") || strings.Contains(cleanCol, "keyword") || strings.Contains(cleanCol, "tag") {
			colIdx["keywords"] = idx
		} else if strings.Contains(cleanCol, "kategori") || strings.Contains(cleanCol, "category") || strings.Contains(cleanCol, "tipe") {
			colIdx["category"] = idx
		}
	}

	var items []KnowledgeItem
	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if len(row) == 0 {
			continue
		}

		symptom := getColVal(row, colIdx["symptom"])
		rootCause := getColVal(row, colIdx["root_cause"])
		remediation := getColVal(row, colIdx["remediation"])
		keywordsRaw := getColVal(row, colIdx["keywords"])
		category := getColVal(row, colIdx["category"])

		if symptom == "" && rootCause == "" {
			continue
		}

		if category == "" {
			category = "GENERAL"
		}

		var steps []string
		if remediation != "" {
			// Split by newline or pipe or semicolon
			rawSteps := strings.FieldsFunc(remediation, func(r rune) bool {
				return r == '\n' || r == '|' || r == ';'
			})
			for _, st := range rawSteps {
				cleanSt := strings.TrimSpace(st)
				if cleanSt != "" {
					steps = append(steps, cleanSt)
				}
			}
		}

		var kws []string
		if keywordsRaw != "" {
			for _, kw := range strings.Split(keywordsRaw, ",") {
				cleanKw := strings.TrimSpace(kw)
				if cleanKw != "" {
					kws = append(kws, cleanKw)
				}
			}
		} else {
			// Auto generate keywords from symptom
			kws = strings.Fields(strings.ToLower(symptom))
		}

		items = append(items, KnowledgeItem{
			ID:               fmt.Sprintf("KB-AUTO-%d-%d", time.Now().Unix(), i),
			Category:         strings.ToUpper(category),
			Keywords:         kws,
			Symptom:          symptom,
			RootCause:        rootCause,
			RemediationSteps: steps,
		})
	}

	return items, nil
}

func getColVal(row []string, idx int) string {
	if idx >= 0 && idx < len(row) {
		return strings.TrimSpace(row[idx])
	}
	return ""
}
