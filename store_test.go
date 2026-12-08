package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/bir-2307-withholding-tracker/internal/cwt"
)

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "book-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("opening the store created the data file before anything was saved")
	}

	withheld := cwt.Centavos(150000)
	err = store.Write(func(book *cwt.Book) error {
		c, err := book.PutCustomer(cwt.Customer{Name: "Alpha Corp", TIN: "111222333000", DefaultRate: 200})
		if err != nil {
			return err
		}
		_, err = book.PutSale(cwt.Sale{CustomerID: c.ID, Invoice: "A-1", InvoiceDate: "2026-02-10", Base: 10000000, Rate: 200, Withheld: &withheld})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the data file is %v, want it readable by its owner only", info.Mode().Perm())
	}
	if leftovers, _ := filepath.Glob(path + ".tmp-*"); len(leftovers) != 0 {
		t.Errorf("temporary files were left behind: %v", leftovers)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(book *cwt.Book) {
		if len(book.Customers) != 1 || len(book.Sales) != 1 || book.Customers[0].TIN != "111-222-333-000" {
			t.Fatalf("reloaded book: %+v", book)
		}
		s := book.Sales[0]
		if s.Base != 10000000 || s.Withheld == nil || *s.Withheld != 150000 || s.Expected() != 150000 {
			t.Errorf("the sale did not survive the file: %+v", s)
		}
		if book.NextID != 3 {
			t.Errorf("next ID after reload is %d, want 3", book.NextID)
		}
	})
}

func TestARefusedWriteSavesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	err = store.Write(func(book *cwt.Book) error {
		_, err := book.PutCustomer(cwt.Customer{Name: ""})
		return err
	})
	if err == nil {
		t.Fatal("a nameless customer was accepted")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("a refused write still created the data file")
	}
}

func TestOpenStoreRefusesADamagedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book-data.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a damaged data file was opened as if it were empty, which would overwrite it on the next save")
	}
	// An empty file is a fresh start, not damage.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err != nil {
		t.Fatalf("an empty data file was refused: %v", err)
	}
}
