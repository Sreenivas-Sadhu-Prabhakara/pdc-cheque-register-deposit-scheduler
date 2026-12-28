package pdc

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
)

// CSVHeader is the column order of the register export.
var CSVHeader = []string{"id", "direction", "country", "party", "bank", "branch", "cheque_no", "amount", "currency",
	"cheque_date", "your_account", "status", "status_date", "corrections", "entered_on"}

// safeCell stops a spreadsheet from running a typed name as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WriteCSV exports every cheque with its derived status. It is a working
// export of this tool's own layout, not any prescribed register.
func WriteCSV(w io.Writer, views []ChequeView) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(CSVHeader); err != nil {
		return err
	}
	for _, v := range views {
		d := v.Details
		rec := []string{v.ID, string(d.Direction), string(d.Jurisdiction), d.Party, d.Bank, d.Branch, d.ChequeNo,
			Plain(d.Amount), string(v.Currency), d.ChequeDate.String(), d.Account, string(v.Status), v.StatusDate.String(),
			strconv.Itoa(len(v.Corrections)), v.EnteredOn.String()}
		for i := range rec {
			rec[i] = safeCell(rec[i])
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
