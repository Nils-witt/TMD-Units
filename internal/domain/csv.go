package domain

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// MaxImportRows caps how many units one CSV import may contain.
const MaxImportRows = 10000

// GroupSeparator separates the group names in the groups column. It is
// neither of the column delimiters ParseCSV accepts.
const GroupSeparator = "|"

// CSV columns. Only ColumnName is required on import; see ParseCSV.
const (
	ColumnID   = "id"
	ColumnName = "name"
	// ColumnGroups holds the names of the unit's groups, joined by
	// GroupSeparator.
	ColumnGroups = "groups"
	// ColumnAttributes holds the unit's attributes as a JSON array, as in the
	// API; it is empty when the unit has none.
	ColumnAttributes = "attributes"
)

// tacticalNameColumns and symbolColumns list the columns of the parts of a
// unit's tactical name and symbol, in the order of their Fields.
var (
	tacticalNameColumns = []string{
		"tactical_organisation", "tactical_regional_association", "tactical_local_association",
		"tactical_function", "tactical_number",
	}
	symbolColumns = []string{
		"symbol_grundzeichen", "symbol_organisation", "symbol_fachaufgabe", "symbol_einheit",
		"symbol_verwaltungsstufe", "symbol_funktion", "symbol_symbol",
	}
)

// ErrInvalidCSV means an import file is not a valid unit CSV.
var ErrInvalidCSV = errors.New("invalid CSV")

// utf8BOM is written in front of exports so spreadsheet programs detect UTF-8.
const utf8BOM = "\xef\xbb\xbf"

// csvColumns returns the export columns, with the groups column only when
// withGroups is set.
func csvColumns(withGroups bool) []string {
	cols := []string{ColumnID, ColumnName}
	cols = append(cols, tacticalNameColumns...)
	cols = append(cols, symbolColumns...)

	cols = append(cols, ColumnAttributes)
	if withGroups {
		cols = append(cols, ColumnGroups)
	}

	return cols
}

// WriteCSV writes units as CSV with a header row. The groups column is only
// written when withGroups is set, since only administrators may assign
// groups and so import it.
func WriteCSV(w io.Writer, list []Unit, withGroups bool) error {
	if _, err := io.WriteString(w, utf8BOM); err != nil {
		return err
	}

	cw := csv.NewWriter(w)
	if err := cw.Write(csvColumns(withGroups)); err != nil {
		return err
	}

	for i := range list {
		u := &list[i]
		record := []string{u.ID.String(), u.Name}

		tn := u.TacticalName
		if tn == nil {
			tn = &TacticalName{}
		}

		for _, f := range tn.Fields() {
			record = append(record, *f)
		}

		sym := u.Symbol
		if sym == nil {
			sym = &UnitSymbol{}
		}

		for _, f := range sym.Fields() {
			record = append(record, *f)
		}

		attrs := ""

		if len(u.Attributes) > 0 {
			b, err := json.Marshal(u.Attributes)
			if err != nil {
				return fmt.Errorf("encode attributes of unit %s: %w", u.ID, err)
			}

			attrs = string(b)
		}

		record = append(record, attrs)

		if withGroups {
			names := make([]string, len(u.Groups))
			for j, g := range u.Groups {
				names[j] = g.Name
			}

			record = append(record, strings.Join(names, GroupSeparator))
		}

		if err := cw.Write(record); err != nil {
			return err
		}
	}

	cw.Flush()

	return cw.Error()
}

// ImportRow is one unit of a CSV import. Fields whose column the file lacks
// are nil: an update leaves them unchanged and a create leaves them empty.
type ImportRow struct {
	// Line is the row's line in the file, for error messages.
	Line int
	// ID is uuid.Nil when the row has none.
	ID   uuid.UUID
	Name string
	// TacticalName and Symbol point to nil to clear them.
	TacticalName **TacticalName
	Symbol       **UnitSymbol
	// Attributes points to the unit's attributes; an empty list clears them.
	Attributes *[]UnitAttribute
	// Groups are group names; a non-nil empty slice removes all groups.
	Groups []string
}

// ParseCSV reads a unit CSV as written by WriteCSV. The delimiter is a comma
// or, as spreadsheet programs in many locales write it, a semicolon; a
// leading UTF-8 BOM is skipped. The header row names the columns in any
// order. Only the name column is required; unknown columns are an error so
// typos don't go unnoticed. Rows without any value are skipped.
func ParseCSV(r io.Reader) ([]ImportRow, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read CSV: %w", err)
	}

	data = bytes.TrimPrefix(data, []byte(utf8BOM))
	firstLine, _, _ := bytes.Cut(data, []byte{'\n'})

	cr := csv.NewReader(bytes.NewReader(data))
	if bytes.Count(firstLine, []byte{';'}) > bytes.Count(firstLine, []byte{','}) {
		cr.Comma = ';'
	}

	cr.FieldsPerRecord = -1

	cols, err := readCSVHeader(cr)
	if err != nil {
		return nil, err
	}

	var rows []ImportRow

	for {
		record, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidCSV, err)
		}

		line, _ := cr.FieldPos(0)

		if !slices.ContainsFunc(record, func(v string) bool { return strings.TrimSpace(v) != "" }) {
			continue
		}

		if len(record) > cols.count {
			return nil, fmt.Errorf("%w: line %d has more fields than the header", ErrInvalidCSV, line)
		}

		if len(rows) == MaxImportRows {
			return nil, fmt.Errorf("%w: at most %d units can be imported at once", ErrInvalidCSV, MaxImportRows)
		}

		row, err := cols.row(record, line)
		if err != nil {
			return nil, err
		}

		rows = append(rows, row)
	}

	return rows, nil
}

// csvHeader is where each column of an import file is.
type csvHeader struct {
	index map[string]int
	count int

	hasTacticalName, hasSymbol, hasGroups, hasAttributes bool
}

// readCSVHeader reads the header row. Columns may come in any order; unknown
// and duplicate columns are an error, and the name column is required.
func readCSVHeader(cr *csv.Reader) (csvHeader, error) {
	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return csvHeader{}, fmt.Errorf("%w: the file is empty", ErrInvalidCSV)
	}

	if err != nil {
		return csvHeader{}, fmt.Errorf("%w: %w", ErrInvalidCSV, err)
	}

	index := map[string]int{}
	known := csvColumns(true)

	for i, col := range header {
		col = strings.ToLower(strings.TrimSpace(col))
		if !slices.Contains(known, col) {
			return csvHeader{}, fmt.Errorf("%w: unknown column %q", ErrInvalidCSV, col)
		}

		if _, dup := index[col]; dup {
			return csvHeader{}, fmt.Errorf("%w: duplicate column %q", ErrInvalidCSV, col)
		}

		index[col] = i
	}

	if _, ok := index[ColumnName]; !ok {
		return csvHeader{}, fmt.Errorf("%w: the %q column is required", ErrInvalidCSV, ColumnName)
	}

	hasAny := func(cols []string) bool {
		return slices.ContainsFunc(cols, func(c string) bool { _, ok := index[c]; return ok })
	}
	_, hasGroups := index[ColumnGroups]
	_, hasAttributes := index[ColumnAttributes]

	return csvHeader{
		index:           index,
		count:           len(header),
		hasTacticalName: hasAny(tacticalNameColumns),
		hasSymbol:       hasAny(symbolColumns),
		hasGroups:       hasGroups,
		hasAttributes:   hasAttributes,
	}, nil
}

// get returns the trimmed value of col in record, empty if the file has no
// such column or the record is short.
func (h csvHeader) get(record []string, col string) string {
	i, ok := h.index[col]
	if !ok || i >= len(record) {
		return ""
	}

	return strings.TrimSpace(record[i])
}

// row parses the record on line. Fields of columns the file lacks stay nil,
// so the import leaves them unchanged.
func (h csvHeader) row(record []string, line int) (ImportRow, error) {
	get := func(col string) string { return h.get(record, col) }

	row := ImportRow{Line: line, Name: get(ColumnName)}
	if v := get(ColumnID); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return ImportRow{}, fmt.Errorf("%w: line %d: invalid id %q", ErrInvalidCSV, line, v)
		}

		row.ID = id
	}

	if h.hasTacticalName {
		tn := &TacticalName{}
		for i, f := range tn.Fields() {
			*f = get(tacticalNameColumns[i])
		}

		row.TacticalName = &tn
	}

	if h.hasSymbol {
		sym := &UnitSymbol{}
		for i, f := range sym.Fields() {
			*f = get(symbolColumns[i])
		}

		row.Symbol = &sym
	}

	if h.hasAttributes {
		attrs, err := parseCSVAttributes(get(ColumnAttributes))
		if err != nil {
			return ImportRow{}, fmt.Errorf("%w: line %d: %w", ErrInvalidCSV, line, err)
		}

		row.Attributes = &attrs
	}

	if h.hasGroups {
		row.Groups = parseCSVGroups(get(ColumnGroups))
	}

	return row, nil
}

// parseCSVAttributes parses the attributes column, a JSON array; empty means
// none.
func parseCSVAttributes(v string) ([]UnitAttribute, error) {
	attrs := []UnitAttribute{}
	if v == "" {
		return attrs, nil
	}

	if err := json.Unmarshal([]byte(v), &attrs); err != nil {
		return nil, errors.New("attributes must be a JSON array of {key, type, value} objects")
	}

	return attrs, nil
}

// parseCSVGroups splits the groups column into distinct group names.
func parseCSVGroups(v string) []string {
	groups := []string{}
	for name := range strings.SplitSeq(v, GroupSeparator) {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(groups, name) {
			groups = append(groups, name)
		}
	}

	return groups
}

// ImportedUnit is a unit an import created or updated.
type ImportedUnit struct {
	Unit    *Unit
	Created bool
	// Changed lists the fields an update changed; it is empty for units the
	// import left as they were.
	Changed []Field
}
