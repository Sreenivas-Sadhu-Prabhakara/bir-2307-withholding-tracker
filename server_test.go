package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/bir-2307-withholding-tracker/internal/cwt"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "book-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, fstest.MapFS{"index.html": {Data: []byte("<title>ui</title>")}})
}

// call sends one request and decodes a JSON answer into out when given.
func call(t *testing.T, s *Server, method, path, body string, wantStatus int, out any) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != wantStatus {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, wantStatus, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s answered %q: %v", method, path, rec.Body.String(), err)
		}
	}
	return rec.Body.String()
}

func TestTheWholeLoopOverHTTP(t *testing.T) {
	s := newTestServer(t)

	var customer cwt.Customer
	call(t, s, "PUT", "/api/customer", `{"name":"Alpha Corp","tin":"111222333000","ratePercent":"2","basis":"invoice"}`, 200, &customer)
	if customer.ID == 0 || customer.DefaultRate != 200 || customer.TIN != "111-222-333-000" {
		t.Fatalf("customer %+v", customer)
	}

	// Amounts go in as typed; a blank rate takes the customer's usual one.
	var sale cwt.Sale
	call(t, s, "PUT", "/api/sale", `{"customerId":1,"invoice":"A-1","invoiceDate":"2026-02-10","basePesos":"100,000.00"}`, 200, &sale)
	if sale.Base != 10000000 || sale.Rate != 200 || sale.Withheld != nil {
		t.Fatalf("sale %+v", sale)
	}
	call(t, s, "PUT", "/api/sale", `{"customerId":1,"invoice":"A-2","invoiceDate":"2026-03-02","basePesos":"50000","ratePercent":"1","withheldPesos":"450.50"}`, 200, &sale)
	if sale.Rate != 100 || sale.Withheld == nil || *sale.Withheld != 45050 {
		t.Fatalf("sale with a stated amount %+v", sale)
	}

	var rec cwt.Reconciliation
	call(t, s, "GET", "/api/reconcile?asOf=2026-05-05", "", 200, &rec)
	if len(rec.Rows) != 1 || rec.Rows[0].Match != cwt.Missing || rec.Rows[0].Urgency != cwt.Urgent || rec.Rows[0].Shortfall != 245050 || len(rec.Alerts) != 1 {
		t.Fatalf("before the certificate: %+v", rec)
	}
	var chase []cwt.Chase
	call(t, s, "GET", "/api/chase?asOf=2026-05-05", "", 200, &chase)
	if len(chase) != 1 || !strings.Contains(chase[0].Letter, "PHP 2,450.50") {
		t.Fatalf("chase %+v", chase)
	}

	var cert cwt.Certificate
	call(t, s, "PUT", "/api/certificate", `{"customerId":1,"from":"01/01/2026","to":"03/31/2026","atc":"wc160","basePesos":"150000","taxPesos":"2,450.50","receivedOn":"2026-05-06","whereKept":"Blue folder"}`, 200, &cert)
	if cert.Tax != 245050 || cert.From != "2026-01-01" || cert.ATC != "WC160" {
		t.Fatalf("certificate %+v", cert)
	}
	call(t, s, "GET", "/api/reconcile?asOf=2026-05-06&year=2026", "", 200, &rec)
	if rec.Rows[0].Match != cwt.Matched || len(rec.Alerts) != 0 || rec.Periods[0].YearToDate != 245050 {
		t.Fatalf("after the certificate: %+v", rec)
	}
	call(t, s, "GET", "/api/chase?asOf=2026-05-06", "", 200, &chase)
	if len(chase) != 0 {
		t.Fatalf("still chasing %+v", chase)
	}

	var state stateResponse
	call(t, s, "GET", "/api/state", "", 200, &state)
	if len(state.Customers) != 1 || len(state.Sales) != 2 || len(state.Certificates) != 1 || state.Sales[0].PeriodKey != "2026-Q1" ||
		state.Certificates[0].PeriodLabel != "Q1 2026 (Jan–Mar)" || len(state.RatePresets) == 0 || state.Defaults.FurnishDays != 20 {
		t.Fatalf("state %+v", state)
	}

	if csv := call(t, s, "GET", "/api/reconciliation.csv?asOf=2026-05-06", "", 200, nil); !strings.Contains(csv, "2026-Q1,Alpha Corp,111-222-333-000,2,150000.00,2450.50,1,150000.00,2450.50,0.00,0.00,matched") {
		t.Errorf("reconciliation csv:\n%s", csv)
	}
	if csv := call(t, s, "GET", "/api/certificates.csv?year=2026", "", 200, nil); !strings.Contains(csv, "2026-Q1,111-222-333-000,Alpha Corp,2026-01-01,2026-03-31,WC160,150000.00,2450.50,2026-05-06,Blue folder") {
		t.Errorf("certificates csv:\n%s", csv)
	}

	// Deleting: a customer with records is refused, then goes once they have.
	call(t, s, "DELETE", "/api/customer?id=1", "", 400, nil)
	call(t, s, "DELETE", "/api/certificate?id=4", "", 200, nil)
	call(t, s, "DELETE", "/api/sale?id=2", "", 200, nil)
	call(t, s, "DELETE", "/api/sale?id=3", "", 200, nil)
	call(t, s, "DELETE", "/api/customer?id=1", "", 200, nil)
	call(t, s, "DELETE", "/api/customer?id=1", "", 400, nil)
	call(t, s, "DELETE", "/api/sale", "", 400, nil)
}

func TestBadRequestsAreRefusedWithAReason(t *testing.T) {
	s := newTestServer(t)
	call(t, s, "PUT", "/api/customer", `{"name":"Alpha Corp"}`, 200, nil)
	bad := []struct{ method, path, body string }{
		{"PUT", "/api/customer", `{"name":""}`},
		{"PUT", "/api/customer", `{"name":"B","ratePercent":"lots"}`},
		{"PUT", "/api/customer", `{"name":"B","surprise":1}`},
		{"PUT", "/api/customer", `not json`},
		{"PUT", "/api/sale", `{"customerId":1,"invoice":"A","invoiceDate":"2026-02-10","basePesos":"12.345"}`},
		{"PUT", "/api/sale", `{"customerId":1,"invoice":"A","invoiceDate":"2026-02-10","basePesos":"10","withheldPesos":"11"}`},
		{"PUT", "/api/sale", `{"customerId":9,"invoice":"A","invoiceDate":"2026-02-10","basePesos":"10"}`},
		{"PUT", "/api/certificate", `{"customerId":1,"from":"2026-01-01","to":"2026-04-30","basePesos":"100","taxPesos":"2","receivedOn":"2026-05-01"}`},
		{"PUT", "/api/certificate", `{"customerId":1,"from":"2026-01-01","to":"2026-03-31","basePesos":"100","taxPesos":"","receivedOn":"2026-05-01"}`},
		{"PUT", "/api/settings", `{"taxpayer":"trust"}`},
		{"GET", "/api/reconcile?asOf=someday", ""},
		{"GET", "/api/reconcile?year=26", ""},
		{"GET", "/api/chase?asOf=31/12/2026", ""},
		{"GET", "/api/certificates.csv?year=x", ""},
		{"POST", "/api/sales.csv", "invoice,base\nA,1\n"},
	}
	for _, c := range bad {
		var answer map[string]string
		call(t, s, c.method, c.path, c.body, 400, &answer)
		if answer["error"] == "" {
			t.Errorf("%s %s %s was refused without saying why", c.method, c.path, c.body)
		}
	}
}

func TestSettingsImportAndSample(t *testing.T) {
	s := newTestServer(t)

	settings := cwt.DefaultSettings()
	settings.BusinessName, settings.Taxpayer, settings.FiscalStartMonth = "Kusina ni Luz Inc.", cwt.Corporation, 4
	raw, _ := json.Marshal(settingsRequest{Settings: settings, TolerancePesos: "2.50"})
	var saved cwt.Settings
	call(t, s, "PUT", "/api/settings", string(raw), 200, &saved)
	if saved.Tolerance != 250 || saved.StartMonth() != 4 || saved.BusinessName != "Kusina ni Luz Inc." {
		t.Fatalf("settings %+v", saved)
	}

	var imported cwt.ImportResult
	call(t, s, "POST", "/api/sales.csv", "customer,invoice,invoice_date,base,rate_percent\nAlpha Corp,A-1,2026-05-10,100000,2\nAlpha Corp,A-2,nope,1,2\n", 200, &imported)
	if imported.Added != 1 || len(imported.NewCustomers) != 1 || len(imported.Warnings) != 1 {
		t.Fatalf("import %+v", imported)
	}
	var rec cwt.Reconciliation
	call(t, s, "GET", "/api/reconcile?asOf=2026-08-20", "", 200, &rec)
	// April-start fiscal year: May 2026 is Q1 of FY2027, return due 60 days after 30 June.
	if r := rec.Rows[0]; r.PeriodKey != "2027-Q1" || r.FilingDue != "2026-08-29" || r.Urgency != cwt.Urgent {
		t.Fatalf("fiscal-year row %+v", r)
	}

	// The sample never mixes with real records.
	call(t, s, "POST", "/api/sample", "", 400, nil)
	fresh := newTestServer(t)
	call(t, fresh, "POST", "/api/sample?asOf=2026-05-05", "", 200, nil)
	call(t, fresh, "GET", "/api/reconcile?asOf=2026-05-05", "", 200, &rec)
	if rec.Totals.Chase != 1088500 || len(rec.Alerts) != 1 {
		t.Fatalf("sample reconciliation totals %+v alerts %+v", rec.Totals, rec.Alerts)
	}
}

func TestAWriteFromAnotherSiteIsRefused(t *testing.T) {
	s := newTestServer(t)
	send := func(origin string) int {
		req := httptest.NewRequest("PUT", "http://127.0.0.1:8080/api/customer", strings.NewReader(`{"name":"Alpha Corp"}`))
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := send("https://elsewhere.example"); code != http.StatusForbidden {
		t.Errorf("a write from another origin got %d", code)
	}
	if code := send("http://127.0.0.1:8080"); code != http.StatusOK {
		t.Errorf("a write from the tool's own page got %d", code)
	}
}

func TestTheInterfaceIsServedWithSafeHeaders(t *testing.T) {
	s := newTestServer(t)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>ui</title>") {
		t.Fatalf("GET / = %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", rec.Header())
	}
}
