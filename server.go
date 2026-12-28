package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/bir-2307-withholding-tracker/internal/cwt"
)

// maxBodyBytes caps every request body. A year of invoices as CSV is well
// inside this.
const maxBodyBytes = 4 << 20 // 4 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/reconcile", s.handleReconcile)
	s.mux.HandleFunc("GET /api/chase", s.handleChase)
	s.mux.HandleFunc("GET /api/reconciliation.csv", s.handleExportReconciliation)
	s.mux.HandleFunc("GET /api/certificates.csv", s.handleExportCertificates)

	s.mux.HandleFunc("PUT /api/customer", s.handlePutCustomer)
	s.mux.HandleFunc("DELETE /api/customer", s.remove((*cwt.Book).RemoveCustomer))
	s.mux.HandleFunc("PUT /api/sale", s.handlePutSale)
	s.mux.HandleFunc("DELETE /api/sale", s.remove((*cwt.Book).RemoveSale))
	s.mux.HandleFunc("PUT /api/certificate", s.handlePutCertificate)
	s.mux.HandleFunc("DELETE /api/certificate", s.remove((*cwt.Book).RemoveCertificate))
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("POST /api/sales.csv", s.handleImportSales)
	s.mux.HandleFunc("POST /api/sample", s.handleSample)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's customers and tax position.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	// A write must come from the tool's own page. A browser always sends
	// Origin on a cross-site write, so another site open in the same browser
	// cannot change the register behind the owner's back.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			writeError(w, http.StatusForbidden, errors.New("this request did not come from the tool's own page"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

// ---------- reads ----------

type stateResponse struct {
	Today        cwt.Date              `json:"today"`
	DataFile     string                `json:"dataFile"`
	Settings     cwt.Settings          `json:"settings"`
	Defaults     cwt.Settings          `json:"defaults"`
	StartMonth   int                   `json:"startMonth"`
	Customers    []cwt.Customer        `json:"customers"`
	Sales        []cwt.SaleView        `json:"sales"`
	Certificates []cwt.CertificateView `json:"certificates"`
	RatePresets  []cwt.RatePreset      `json:"ratePresets"`
	SalesColumns []string              `json:"salesColumns"`
	// PayableRuleFrom lets the page name the date in one place: the Go constant.
	PayableRuleFrom cwt.Date `json:"payableRuleFrom"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:        cwt.Today(),
		DataFile:     s.store.Path(),
		Defaults:     cwt.DefaultSettings(),
		RatePresets:  cwt.RatePresets(),
		SalesColumns: cwt.SalesColumns,

		PayableRuleFrom: cwt.PayableRuleFrom,
	}
	s.store.Read(func(book *cwt.Book) {
		out.Settings = book.Settings
		out.StartMonth = book.Settings.StartMonth()
		out.Customers = append([]cwt.Customer{}, book.Customers...)
		out.Sales = book.SaleViews()
		out.Certificates = book.CertificateViews()
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) reconciliation(r *http.Request) (cwt.Reconciliation, error) {
	asOf, err := asOfParam(r)
	if err != nil {
		return cwt.Reconciliation{}, err
	}
	year, err := yearParam(r)
	if err != nil {
		return cwt.Reconciliation{}, err
	}
	var out cwt.Reconciliation
	s.store.Read(func(book *cwt.Book) { out = book.Reconcile(asOf, year) })
	return out, nil
}

func (s *Server) handleReconcile(w http.ResponseWriter, r *http.Request) {
	out, err := s.reconciliation(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleChase(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out []cwt.Chase
	s.store.Read(func(book *cwt.Book) { out = book.ChaseList(asOf) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleExportReconciliation(w http.ResponseWriter, r *http.Request) {
	rec, err := s.reconciliation(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="2307-reconciliation.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the owner simply downloads it again.
	_ = cwt.WriteReconciliationCSV(w, rec)
}

func (s *Server) handleExportCertificates(w http.ResponseWriter, r *http.Request) {
	year, err := yearParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="2307-certificates.csv"`)
	s.store.Read(func(book *cwt.Book) { _ = book.WriteCertificatesCSV(w, year) })
}

// ---------- writes ----------

// Amounts and rates arrive as the owner typed them — "12,500.00", "2" — and
// are read by the same tested parsers the CSV import uses, so the interface
// never does arithmetic on money.

type customerRequest struct {
	cwt.Customer
	RatePercent string `json:"ratePercent"`
}

func (s *Server) handlePutCustomer(w http.ResponseWriter, r *http.Request) {
	var in customerRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.RatePercent) != "" {
		rate, err := cwt.ParseRate(in.RatePercent)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		in.DefaultRate = rate
	}
	var saved cwt.Customer
	s.write(w, func(book *cwt.Book) (err error) {
		saved, err = book.PutCustomer(in.Customer)
		return err
	}, func() any { return saved })
}

type saleRequest struct {
	cwt.Sale
	BasePesos     string `json:"basePesos"`
	RatePercent   string `json:"ratePercent"`
	WithheldPesos string `json:"withheldPesos"`
}

func (s *Server) handlePutSale(w http.ResponseWriter, r *http.Request) {
	var in saleRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	sale, err := in.sale()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved cwt.Sale
	s.write(w, func(book *cwt.Book) (err error) {
		// A blank rate means the customer's usual one.
		if strings.TrimSpace(in.RatePercent) == "" {
			customer, _ := book.Customer(sale.CustomerID)
			sale.Rate = customer.DefaultRate
		}
		saved, err = book.PutSale(sale)
		return err
	}, func() any { return saved })
}

func (in saleRequest) sale() (cwt.Sale, error) {
	sale := in.Sale
	sale.Withheld = nil
	var err error
	if sale.Base, err = cwt.ParsePesos(in.BasePesos); err != nil {
		return sale, fmt.Errorf("income payment: %w", err)
	}
	if strings.TrimSpace(in.RatePercent) != "" {
		if sale.Rate, err = cwt.ParseRate(in.RatePercent); err != nil {
			return sale, err
		}
	}
	if strings.TrimSpace(in.WithheldPesos) != "" {
		withheld, err := cwt.ParsePesos(in.WithheldPesos)
		if err != nil {
			return sale, fmt.Errorf("amount withheld: %w", err)
		}
		sale.Withheld = &withheld
	}
	return sale, nil
}

type certificateRequest struct {
	cwt.Certificate
	BasePesos string `json:"basePesos"`
	TaxPesos  string `json:"taxPesos"`
}

func (s *Server) handlePutCertificate(w http.ResponseWriter, r *http.Request) {
	var in certificateRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var err error
	if in.Base, err = cwt.ParsePesos(in.BasePesos); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("income payment: %w", err))
		return
	}
	if in.Tax, err = cwt.ParsePesos(in.TaxPesos); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("tax withheld: %w", err))
		return
	}
	var saved cwt.Certificate
	s.write(w, func(book *cwt.Book) (err error) {
		saved, err = book.PutCertificate(in.Certificate)
		return err
	}, func() any { return saved })
}

type settingsRequest struct {
	cwt.Settings
	TolerancePesos string `json:"tolerancePesos"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.TolerancePesos) != "" {
		tolerance, err := cwt.ParsePesos(in.TolerancePesos)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("rounding tolerance: %w", err))
			return
		}
		in.Tolerance = tolerance
	}
	var saved cwt.Settings
	s.write(w, func(book *cwt.Book) error {
		if err := book.SetSettings(in.Settings); err != nil {
			return err
		}
		saved = book.Settings
		return nil
	}, func() any { return saved })
}

// remove builds the handler for deleting one thing by ?id=.
func (s *Server) remove(del func(*cwt.Book, int) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.URL.Query().Get("id"))
		if err != nil {
			writeError(w, http.StatusBadRequest, errors.New("which one? the id is missing"))
			return
		}
		s.write(w, func(book *cwt.Book) error { return del(book, id) }, func() any { return map[string]int{"removed": id} })
	}
}

func (s *Server) handleImportSales(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	var out cwt.ImportResult
	s.write(w, func(book *cwt.Book) (err error) {
		out, err = book.ImportSales(strings.NewReader(string(body)))
		return err
	}, func() any { return out })
}

func (s *Server) handleSample(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, func(book *cwt.Book) error { return book.LoadSample(asOf) }, func() any { return map[string]bool{"loaded": true} })
}

// ---------- plumbing ----------

// write runs one change against the book and answers with what it produced.
// A change the domain refuses is the caller's mistake; one that passed and
// then could not be saved is the machine's, and says so.
func (s *Server) write(w http.ResponseWriter, change func(*cwt.Book) error, result func() any) {
	refused := false
	err := s.store.Write(func(book *cwt.Book) error {
		err := change(book)
		refused = err != nil
		return err
	})
	switch {
	case refused:
		writeError(w, http.StatusBadRequest, err)
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
	default:
		writeJSON(w, http.StatusOK, result())
	}
}

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today, but it can be set to look ahead — "what will still be
// missing on filing day?" — or back.
func asOfParam(r *http.Request) (cwt.Date, error) {
	parsed, err := cwt.ParseDate(r.URL.Query().Get("asOf"))
	if err != nil {
		return "", err
	}
	if parsed.Zero() {
		return cwt.Today(), nil
	}
	return parsed, nil
}

// yearParam reads the taxable year in view; absent or empty means all of them.
func yearParam(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("year"))
	if raw == "" {
		return 0, nil
	}
	year, err := strconv.Atoi(raw)
	if err != nil || year < 1990 || year > 2200 {
		return 0, fmt.Errorf("%q is not a taxable year", raw)
	}
	return year, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
