package gamedata

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestMarketCategory(t *testing.T) {
	for _, c := range []struct{ item, want string }{
		{`<i uniquename="A" shopcategory="a" shopsubcategory1="b" shopsubcategory2="c" shopsubcategory3="d" />`, "a/b/c/d"},
		{`<i uniquename="A" shopcategory="a" shopsubcategory2="c" showinmarketplace="true" />`, "a"},
		{`<i uniquename="A" shopcategory="a" showinmarketplace="false" />`, ""},
		{`<i uniquename="A_NONTRADABLE" shopcategory="a" />`, ""},
		{`<i uniquename="A" />`, ""},
	} {
		token, err := xml.NewDecoder(strings.NewReader(c.item)).Token()
		if err != nil {
			t.Fatal(err)
		}
		if got := marketCategory(token.(xml.StartElement)); got != c.want {
			t.Errorf("%s = %q, want %q", c.item, got, c.want)
		}
	}
}
