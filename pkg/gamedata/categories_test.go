package gamedata

import (
	"encoding/xml"
	"reflect"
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

func TestMenu(t *testing.T) {
	const text = `<items><shopcategories>
		<shopcategory id="w"><shopsubcategory id="axe"><shopsubcategory2 id="big"><shopsubcategory3 id="old" /><shopsubcategory3 id="new" /></shopsubcategory2><shopsubcategory2 id="small" /></shopsubcategory></shopcategory>
		<shopcategory id="bags"><shopsubcategory id="satchel" /></shopcategory>
		<shopcategory id="empty" />
		<shopcategory id="nameless" />
		<shopcategory id="untranslated" />
	</shopcategories></items>`
	var categories []Category
	if err := eachElement(xml.NewDecoder(strings.NewReader(text)), func(depth int, element xml.StartElement) {
		if depth > 2 {
			addCategory(&categories, depth-3, element)
		}
	}); err != nil {
		t.Fatal(err)
	}
	const top, sub = "@MARKETPLACEGUI_ROLLOUT_SHOPCATEGORY_", "@MARKETPLACEGUI_ROLLOUT_SHOPSUBCATEGORY_"
	got := menu(categories, []Item{
		{Name: "a", Category: "w/axe/big/old"}, {Name: "b", Category: "w/axe/big/new"}, {Name: "c", Category: "w/axe/small"},
		{Name: "d", Category: "bags"}, {Name: "e", Category: "bags/satchel"},
		{Category: "nameless"}, {Name: "f", Category: "untranslated"},
	}, map[string]string{
		top + "W": "Weapons", sub + "AXE": "Axe", sub + "BIG": "Big", sub + "SMALL": "Small", sub + "OLD": "Old", sub + "NEW": "New",
		top + "BAGS": "Bags", sub + "SATCHEL": "Satchel", top + "EMPTY": "Empty", top + "NAMELESS": "Nameless",
	})
	want := []Category{
		// All the weapons are axes.
		{"w", "Weapons", []Category{
			{"w/axe/big", "Big", []Category{{"w/axe/big/old", "Old", nil}, {"w/axe/big/new", "New", nil}}},
			{"w/axe/small", "Small", nil},
		}},
		// Not all the bags are satchels.
		{"bags", "Bags", []Category{{"bags/satchel", "Satchel", nil}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("menu = %+v\nwant %+v", got, want)
	}
}

// One without an ID is left out, and then the ones inside it have nothing above them.
func TestCategoryWithoutTheOneAbove(t *testing.T) {
	var categories []Category
	element := func(id string) xml.StartElement {
		return xml.StartElement{Attr: []xml.Attr{{Name: xml.Name{Local: "id"}, Value: id}}}
	}
	addCategory(&categories, 0, element(""))
	addCategory(&categories, 1, element("axe"))
	if len(categories) != 0 {
		t.Errorf("categories = %+v", categories)
	}
}
