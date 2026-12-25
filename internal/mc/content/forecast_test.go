package content

import (
	"testing"

	"github.com/skulls562/colmena/internal/fault"
)

func TestForecastPlansWithoutTouchingAnything(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("Lib", "1", 0, plugin(t, "Lib", ""), paperOnly)
	f.shop.publish("Main", "1", 0, plugin(t, "Main", ""), paperOnly, needs("Lib"))
	f.shop.publish("Mod", "1", 0, fabric(t, "mod", ""), fabricOnly)
	f.shop.publish("Cliente", "1", 0, plugin(t, "Cliente", ""), paperOnly)
	p := f.shop.projects["Cliente"]
	p.Side.Server = SupportUnsupported
	f.shop.projects["Cliente"] = p
	target, err := TargetFor("paper", "26.3")
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.Forecast(ctx, "tienda", target, nil, []string{"Main", "Mod", "Cliente", "Lib", "noexiste"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Picks) != 2 || out.Picks[0].Project.ID != "Main" || !out.Picks[0].Requested || out.Picks[1].Project.ID != "Lib" || !out.Picks[1].Requested {
		t.Errorf("%+v", out.Picks)
	}
	if len(out.Skipped) != 3 || out.Skipped[0].Name != "Mod" || out.Skipped[1].Name != "Cliente" || out.Skipped[2].Reason == "" {
		t.Errorf("%+v", out.Skipped)
	}
	if len(f.shop.fetched) != 0 {
		t.Error("prever no descarga")
	}
	f.expect()

	f.install("Lib")
	out, err = f.Forecast(ctx, "tienda", target, f.list(), []string{"Main", "Lib"})
	if err != nil || len(out.Picks) != 1 || len(out.Skipped) != 1 {
		t.Errorf("lo instalado no se repite: %+v %v", out, err)
	}
	if _, err := f.Forecast(ctx, "tienda", target, nil, []string{"../x"}); !fault.Is(err, fault.KindInvalid) {
		t.Error(err)
	}
	if _, err := f.Forecast(ctx, "otra", target, nil, nil); err == nil {
		t.Error("esa tienda no existe")
	}
	f.shop.err = fault.Unavailable("sin red")
	if _, err := f.Forecast(ctx, "tienda", target, nil, []string{"Main"}); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("sin red no es que no exista: %v", err)
	}
}

func TestNamesAreCompared(t *testing.T) {
	if !Same("Essentials X", "essentialsx") || Same("", "") || !Resembles("Chunky", "Chunky Border") || Resembles("a", "abc") {
		t.Error("comparación de nombres")
	}
}
