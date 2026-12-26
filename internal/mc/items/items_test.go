package items

import (
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	list := Parse(map[string]string{
		"item.minecraft.bread": "Bread", "block.minecraft.stone": "Stone", "block.minecraft.water": "Water",
		"block.minecraft.wall_torch": "Wall Torch", "block.minecraft.oak_wall_sign": "Sign", "block.minecraft.cobblestone_wall": "Cobblestone Wall",
		"block.minecraft.potted_fern": "Potted Fern", "item.minecraft.potion.effect.water": "Water Bottle", "gui.done": "Done",
	}, map[string]string{"item.minecraft.bread": "Pan"})
	var ids []string
	for _, i := range list {
		ids = append(ids, i.ID)
	}
	want := []string{"minecraft:bread", "minecraft:cobblestone_wall", "minecraft:stone"}
	if !slices.Equal(ids, want) || list[0].ES != "Pan" || list[2].ES != "Stone" {
		t.Errorf("%v %+v", ids, list)
	}
}

func TestGetRejectsBadVersion(t *testing.T) {
	s := New(Options{Dir: t.TempDir()})
	for _, v := range []string{"", "../x", "1.12.2", "latest"} {
		if got := s.Get(v); got.State != Unavailable {
			t.Errorf("%q: %s", v, got.State)
		}
	}
}
