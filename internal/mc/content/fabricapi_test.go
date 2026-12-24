package content

import (
	"strings"
	"testing"
)

func TestFabricAPIComesAlongWhenTheJarAsksForIt(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.id = "modrinth"
	const asks = `,"depends":{"fabric-api-base":"*","fabric-lifecycle-events-v1":"*","fabric-permissions-api-v0":"*"}`
	f.shop.publish("Spark", "1", 0, fabric(t, "spark", asks), fabricOnly) // su tienda no dice que la necesite
	place := func(id string) Result {
		t.Helper()
		out, err := f.Install(ctx, f.place, Install{Source: "modrinth", ID: id}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// Si no está en la tienda, se instala igual y la revisión avisa una sola vez, con su arreglo.
	place("Spark")
	f.expect("Spark-1.jar")
	c := f.codes()["missing_dependency"]
	if !strings.Contains(c.Title+c.Detail, "Falta") || c.Action != nil && c.Action.ID != fabricAPIID {
		t.Errorf("%+v", c)
	}
	list, err := f.Audit(ctx, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	var api []Finding
	for _, x := range list {
		if strings.Contains(x.Title, fabricAPIName) {
			api = append(api, x)
		}
	}
	if len(api) != 1 || api[0].Severity != Bad || api[0].Action == nil || api[0].Action.ID != fabricAPIID {
		t.Fatalf("%+v", api)
	}
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}

	f.shop.publish(fabricAPIID, "1", 0, fabric(t, "fabric-api", `,"provides":["fabric-api-base","fabric-lifecycle-events-v1"]`), fabricOnly)
	out := place("Spark")
	f.expect(fabricAPIID+"-1.jar", "Spark-1.jar")
	if len(out.Installed) != 2 || out.Installed[1].Requested || len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "Fabric API") {
		t.Errorf("%+v", out)
	}
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}
	f.expect() // las dos, de una vez

	// Con ella puesta no se repite.
	place(fabricAPIID)
	if out := place("Spark"); len(out.Installed) != 1 || len(out.Warnings) != 0 {
		t.Errorf("%+v", out)
	}
	for id, want := range map[string]bool{"fabric": true, "fabric-api": true, "fabric-networking-api-v1": true, "fabric-permissions-api-v0": false, "fabric-language-kotlin": false, "sodium": false} {
		if fabricAPIPart(Target{Software: "fabric"}, id) != want || fabricAPIPart(Target{Software: "neoforge"}, id) {
			t.Error(id)
		}
	}
}
