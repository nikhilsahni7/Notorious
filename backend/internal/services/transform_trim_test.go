package services

import (
	"testing"

	"notorious-backend/internal/config"
)

func TestTransformDocumentTrimsWhitespace(t *testing.T) {
	svc := &OpenSearchService{cfg: &config.Config{}}
	doc := svc.TransformDocument(map[string]interface{}{
		"mobile":  "  7257098563 ",
		"alt":     " 8809902543\t",
		"name":    "  Ajay Kumar ",
		"fname":   " Madan Lal\n",
		"address": "  S/O Madan Lal, Gali 9  ",
		"id":      " 5073470541 ",
		"email":   " Test@Example.com ",
	})
	cases := map[string][2]string{
		"Mobile": {doc.Mobile, "7257098563"},
		"Alt":    {doc.Alt, "8809902543"},
		"Name":   {doc.Name, "Ajay Kumar"},
		"Fname":  {doc.Fname, "Madan Lal"},
		"ID":     {doc.ID, "5073470541"},
		"Email":  {doc.Email, "Test@Example.com"},
	}
	for field, tc := range cases {
		if tc[0] != tc[1] {
			t.Errorf("%s: got %q want %q", field, tc[0], tc[1])
		}
	}
	if doc.Address != "S/O Madan Lal, Gali 9" || doc.AltAddress != doc.Address {
		t.Errorf("Address: got %q alt %q", doc.Address, doc.AltAddress)
	}
	if doc.Region != "pan-india" {
		t.Errorf("Region default broken: %q", doc.Region)
	}
}
