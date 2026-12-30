package api

import (
	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/mc/modpack"
	"github.com/skulls562/colmena/internal/store"
)

// Veredictos de cómo correrá un modpack en este equipo.
const (
	fitOK    = "ok"
	fitTight = "tight"
	fitNo    = "no"
)

const (
	// worldDiskMB es el sitio para el servidor, Java y un mundo recién creado, además del pack.
	worldDiskMB = 2048
	// spareDiskMB es el margen por debajo del cual el disco va justo: el mundo y las copias crecen.
	spareDiskMB = 8192
)

// packFit compara lo que pide un pack con lo que tiene el equipo. Los 0 son «no se sabe».
type packFit struct {
	Verdict string `json:"verdict"`
	// Why es qué manda en el veredicto: ram, ram_free o disk; vacío si va bien.
	Why        string `json:"why,omitempty"`
	NeedRAM    int    `json:"need_ram_mb"`
	TotalRAM   int    `json:"total_ram_mb"`
	FreeRAM    int    `json:"free_ram_mb"`
	NeedDiskMB int    `json:"need_disk_mb"`
	FreeDiskMB int    `json:"free_disk_mb"`
}

// packRAM estima la memoria del juego según los mods que se instalan: los packs no la declaran.
func packRAM(p modpack.Preview) int {
	mods := 0
	for _, m := range p.Mods {
		if m.Group != content.ClientSide {
			mods++
		}
	}
	mods = max(mods, p.Files)
	switch {
	case mods <= 50:
		return 4096
	case mods <= 150:
		return 6144
	}
	return 8192
}

func judgeFit(f packFit, diskKnown bool) packFit {
	need := java.Footprint(f.NeedRAM)
	switch {
	case f.TotalRAM > 0 && need > f.TotalRAM:
		f.Verdict, f.Why = fitNo, "ram"
	case diskKnown && f.FreeDiskMB < f.NeedDiskMB:
		f.Verdict, f.Why = fitNo, "disk"
	case f.TotalRAM > 0 && need > f.TotalRAM*3/4:
		f.Verdict, f.Why = fitTight, "ram"
	case f.FreeRAM > 0 && need > f.FreeRAM:
		f.Verdict, f.Why = fitTight, "ram_free"
	case diskKnown && f.FreeDiskMB < f.NeedDiskMB+spareDiskMB:
		f.Verdict, f.Why = fitTight, "disk"
	default:
		f.Verdict = fitOK
	}
	return f
}

// affordable baja una memoria propuesta para el juego a la que cabe en la cuenta de quien crea el servidor.
func affordable(u store.User, heapMB int) int {
	if u.Role == store.RoleAdmin {
		return heapMB
	}
	return min(heapMB, max(1024, java.HeapFor(u.MaxRAMMB)/256*256))
}

// packView es la vista previa con el veredicto para este equipo y la memoria que cabe en la cuenta.
func (s *Server) packView(u store.User, p modpack.Preview) packView {
	v := viewPack(p)
	free, err := disk.Free(s.Library.Modpacks.Dir)
	freeDisk := 0
	if err == nil {
		freeDisk = int(free >> 20)
	}
	total := isolate.TotalRAMMB()
	v.Fit = judgeFit(packFit{NeedRAM: packRAM(p), TotalRAM: total, FreeRAM: isolate.FreeRAMMB(),
		NeedDiskMB: int(p.Size>>20) + worldDiskMB, FreeDiskMB: freeDisk}, err == nil)
	if total > 0 {
		v.RecommendedRAM = max(1024, min(v.Fit.NeedRAM, java.HeapFor(total*3/5)/512*512))
	}
	v.RecommendedRAM = affordable(u, v.RecommendedRAM)
	return v
}
