package players

import "slices"

// Arreglos que propone la comprobación previa. Se validan, se confirman y se ejecutan igual que las demás
// acciones, pero no salen en su lista: solo tienen sentido junto al
// problema que resuelven, y una de ellas abre el servidor.
const (
	RepairAccounts  = "online_mode_on"
	RepairWhitelist = "whitelist_property_off"
	RepairProxies   = "allow_proxies"
	RepairUnread    = "drop_unread_settings"
)

var repairs = []Action{
	{ID: RepairAccounts, Group: "settings", Title: "Comprobar cuentas de Minecraft", Kind: KindSetting, Template: "online-mode=true", When: anyPhase, Admin: true,
		Description: "Solo entran cuentas compradas y verificadas. Se aplica al reiniciar; quien no tenga una dejará de poder entrar.", Danger: always},
	{ID: RepairWhitelist, Group: "settings", Title: "Apagar la lista blanca", Kind: KindSetting, Template: "white-list=false", When: idle, Admin: true,
		Description: "Cualquiera que conozca la dirección podrá entrar.", Danger: always},
	{ID: RepairProxies, Group: "settings", Title: "Admitir las conexiones de la portería", Kind: KindSetting, Template: "prevent-proxy-connections=false", When: anyPhase, Admin: true,
		Description: "Con la portería delante, todas las conexiones llegan desde este equipo. Se aplica al reiniciar."},
	{ID: RepairUnread, Group: "settings", Title: "Quitar los ajustes que ya no se leen", Kind: KindSetting, Template: "quitar de server.properties los ajustes que ya no se leen", When: idle,
		Description: "Limpia server.properties. No cambia nada del juego.", Danger: always},
}

// Lookup busca una acción por su id, también entre los arreglos.
func Lookup(id string) (Action, bool) {
	if a, ok := Find(id); ok {
		return a, true
	}
	i := slices.IndexFunc(repairs, func(a Action) bool { return a.ID == id })
	if i < 0 {
		return Action{}, false
	}
	return repairs[i], true
}
