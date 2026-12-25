package app

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// En Windows Go ignora 0700 y 0600: lo creado hereda los permisos de la carpeta que lo contiene, y en
// la raíz de un disco eso incluye a todas las cuentas del equipo. Aquí se cambian por una lista
// propia, sin herencia de fuera: la cuenta que ejecuta Colmena, SYSTEM y Administradores (los usan
// el antivirus y las copias de seguridad de Windows). Nunca se cambia el propietario.

const (
	sidSystem         = "S-1-5-18"
	sidAdministrators = "S-1-5-32-544"
	sidCreatorOwner   = "S-1-3-0" // quien cree algo dentro: solo puede ser alguien que ya entra
	sidOwnerRights    = "S-1-3-4" // el propietario, que se comprueba aparte

	fullAccess  = 0x1F01FF // FILE_ALL_ACCESS
	inheritable = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE

	longPathLimit = 1 << 15
)

// permission es una entrada de la lista de permisos.
type permission struct {
	sid   string
	allow bool
	mask  windows.ACCESS_MASK
	flags uint8
}

// permissions es quién puede entrar en una carpeta o archivo.
type permissions struct {
	owner string
	// protected: no hereda de la carpeta que lo contiene.
	protected bool
	// open: no hay lista, y entonces Windows deja pasar a cualquiera.
	open bool
	list []permission
	acl  *windows.ACL
}

func secureDir(dir string) error { return closeDir(dir, onlyOurs) }

// closeDir cierra una carpeta. fits dice si se puede: cerrar lo que se comparte dejaría a otros sin lo suyo.
func closeDir(dir string, fits func(string) error) error {
	path, me, err := permissionTarget(dir)
	if err != nil {
		return err
	}
	now, err := readPermissions(path)
	if err != nil {
		return err
	}
	if err := now.mine(me); err != nil {
		return err
	}
	acl, err := privateACL(me, inheritable)
	if err != nil {
		return err
	}
	if now.exactly(me, inheritable) {
		return nil
	}
	if err := fits(path); err != nil {
		if now.private(me) {
			return nil // p. ej. dentro del perfil del usuario: ya no entra nadie más
		}
		return err
	}
	return replaceACL(path, now, acl, func() error { return tryDir(path) })
}

func secureFile(name string) error {
	path, me, err := permissionTarget(name)
	if err != nil {
		return err
	}
	now, err := readPermissions(path)
	if err != nil {
		return err
	}
	if err := now.mine(me); err != nil || now.private(me) {
		return err // lo normal: hereda de la carpeta ya protegida
	}
	acl, err := privateACL(me, 0)
	if err != nil {
		return err
	}
	return replaceACL(path, now, acl, func() error { return tryFile(path) })
}

// permissionTarget resuelve los enlaces, comprueba que el disco admite permisos y dice quién
// ejecuta Colmena.
func permissionTarget(name string) (path, me string, err error) {
	if path, err = finalPath(name); err != nil {
		return "", "", err
	}
	if err := permanentVolume(path); err != nil {
		return "", "", err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", "", fmt.Errorf("averiguar la cuenta actual: %w", err)
	}
	return path, user.User.Sid.String(), nil
}

func finalPath(name string) (string, error) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return "", err
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	h, err := windows.CreateFile(ptr, windows.FILE_READ_ATTRIBUTES, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	return handleFinalPath(h)
}

func handleFinalPath(h windows.Handle) (string, error) {
	buf := make([]uint16, longPathLimit)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	if n >= uint32(len(buf)) {
		return "", windows.ERROR_FILENAME_EXCED_RANGE
	}
	return windows.UTF16ToString(buf[:n]), nil
}

func longPath(name string) (string, error) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, longPathLimit)
	n, err := windows.GetLongPathName(ptr, &buf[0], uint32(len(buf)))
	if err != nil {
		return "", err
	}
	if n >= uint32(len(buf)) {
		return "", windows.ERROR_FILENAME_EXCED_RANGE
	}
	return windows.UTF16ToString(buf[:n]), nil
}

// closeDirNoFollow cierra una carpeta sin seguir uniones ni enlaces simbólicos y aplicando los
// permisos sobre el propio descriptor abierto.
func closeDirNoFollow(dir string) error {
	ptr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	const access = windows.READ_CONTROL | windows.WRITE_DAC | windows.FILE_READ_ATTRIBUTES
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	const flags = windows.FILE_FLAG_BACKUP_SEMANTICS | windows.FILE_FLAG_OPEN_REPARSE_POINT
	h, err := windows.CreateFile(ptr, access, share, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("es un enlace y no se puede usar")
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return errors.New("no es una carpeta")
	}
	final, err := handleFinalPath(h)
	if err != nil {
		return err
	}
	if err := permanentVolume(final); err != nil {
		return err
	}
	long, err := longPath(dir)
	if err != nil || !strings.EqualFold(strings.TrimPrefix(final, `\\?\`), long) {
		return errors.New("la carpeta apunta a otro sitio")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("averiguar la cuenta actual: %w", err)
	}
	me := user.User.Sid.String()
	now, err := readPermissionsHandle(h)
	if err != nil {
		return err
	}
	if err := now.mine(me); err != nil {
		return err
	}
	acl, err := privateACL(me, inheritable)
	if err != nil {
		return err
	}
	if now.exactly(me, inheritable) {
		return nil
	}
	if err := setACLHandle(h, acl, true); err != nil {
		return fmt.Errorf("cambiar los permisos: %w", err)
	}
	if err := tryDir(final); err != nil {
		return errors.Join(fmt.Errorf("con los permisos nuevos no se podía trabajar y se dejaron los de antes: %w", err),
			setACLHandle(h, now.acl, now.protected))
	}
	return nil
}

// permanentVolume rechaza los discos donde una lista de permisos no se guarda o podría dejar fuera
// al dueño: en una unidad de red o en un pendrive que va a otro PC, esta cuenta no es la misma.
func permanentVolume(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	root := make([]uint16, longPathLimit)
	if err := windows.GetVolumePathName(name, &root[0], uint32(len(root))); err != nil {
		return fmt.Errorf("averiguar el disco: %w", err)
	}
	switch windows.GetDriveType(&root[0]) {
	case windows.DRIVE_REMOTE:
		return errors.New("está en una unidad de red")
	case windows.DRIVE_REMOVABLE:
		return errors.New("está en un disco extraíble")
	}
	var flags uint32
	if err := windows.GetVolumeInformation(&root[0], nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return fmt.Errorf("leer el tipo de disco: %w", err)
	}
	if flags&windows.FILE_PERSISTENT_ACLS == 0 {
		return errors.New("el disco no guarda permisos (FAT32 o exFAT)")
	}
	return nil
}

func readPermissions(path string) (permissions, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return permissions{}, fmt.Errorf("leer los permisos: %w", err)
	}
	return parsePermissions(sd)
}

func readPermissionsHandle(h windows.Handle) (permissions, error) {
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return permissions{}, fmt.Errorf("leer los permisos: %w", err)
	}
	return parsePermissions(sd)
}

func parsePermissions(sd *windows.SECURITY_DESCRIPTOR) (permissions, error) {
	owner, _, err := sd.Owner()
	if err != nil {
		return permissions{}, fmt.Errorf("leer el propietario: %w", err)
	}
	control, _, err := sd.Control()
	if err != nil {
		return permissions{}, fmt.Errorf("leer los permisos: %w", err)
	}
	acl, _, err := sd.DACL()
	if err != nil && !errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) {
		return permissions{}, fmt.Errorf("leer los permisos: %w", err)
	}
	list, err := listACL(acl)
	return permissions{owner.String(), control&windows.SE_DACL_PROTECTED != 0, acl == nil, list, acl}, err
}

func listACL(acl *windows.ACL) ([]permission, error) {
	if acl == nil {
		return nil, nil
	}
	list := make([]permission, 0, acl.AceCount)
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return nil, fmt.Errorf("leer los permisos: %w", err)
		}
		p := permission{allow: true, mask: ace.Mask, flags: ace.Header.AceFlags}
		switch ace.Header.AceType {
		case windows.ACCESS_ALLOWED_ACE_TYPE, windows.ACCESS_DENIED_ACE_TYPE:
			p.allow = ace.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE
			p.sid = (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		default: // condicionales y demás: sin SID conocido cuentan como de otra persona
		}
		list = append(list, p)
	}
	return list, nil
}

// trusted son las cuentas que deben conservar el acceso.
func trusted(me string) []string {
	return slices.Compact([]string{me, sidSystem, sidAdministrators}) // Colmena puede correr como SYSTEM
}

// mine comprueba que ni el propietario ni la lista son de otra persona. Si lo son, no se toca nada:
// quitarla la dejaría sin sus datos (alguien abrió Colmena con otra cuenta de administrador), y si
// preparó la carpeta a propósito, como propietaria volvería a abrirla.
func (p permissions) mine(me string) error {
	if !slices.Contains(trusted(me), p.owner) {
		return errOtherOwner
	}
	reserved := false
	for _, e := range p.list {
		switch {
		case !e.allow || e.sid == sidSystem || e.sid == sidAdministrators:
		case e.sid != me && isAccount(e.sid):
			reserved = true
		default:
			return nil // esta cuenta ya entra, o entra un grupo entero: no está reservada
		}
	}
	if reserved {
		return errors.New("está reservada para otra cuenta; abre Colmena con ella")
	}
	return nil
}

// isAccount distingue las cuentas (locales, de dominio o de Microsoft Entra) de los grupos de Windows.
func isAccount(sid string) bool {
	return strings.HasPrefix(sid, "S-1-5-21-") || strings.HasPrefix(sid, "S-1-12-1-")
}

// private dice si nadie más puede entrar, aunque los permisos se hereden.
func (p permissions) private(me string) bool {
	return !p.open && !slices.ContainsFunc(p.list, func(e permission) bool {
		return e.allow && e.sid != sidCreatorOwner && e.sid != sidOwnerRights && !slices.Contains(trusted(me), e.sid)
	})
}

// exactly dice si la lista ya es la que pondría Colmena.
func (p permissions) exactly(me string, flags uint8) bool {
	return p.protected && !p.open && sameList(p.list, me, flags)
}

func sameList(list []permission, me string, flags uint8) bool {
	want := trusted(me)
	if len(list) != len(want) {
		return false
	}
	return !slices.ContainsFunc(want, func(sid string) bool {
		return !slices.Contains(list, permission{sid, true, fullAccess, flags})
	})
}

// privateACL crea la lista de permisos y comprueba, antes de que nadie la use, que incluye a me.
func privateACL(me string, flags uint8) (*windows.ACL, error) {
	inherit := ""
	if flags == inheritable {
		inherit = "OICI"
	}
	text := "D:P"
	for _, sid := range trusted(me) {
		text += fmt.Sprintf("(A;%s;FA;;;%s)", inherit, sid)
	}
	sd, err := windows.SecurityDescriptorFromString(text)
	if err != nil {
		return nil, fmt.Errorf("preparar los permisos: %w", err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return nil, fmt.Errorf("preparar los permisos: %w", err)
	}
	list, err := listACL(acl)
	if err != nil {
		return nil, err
	}
	if !sameList(list, me, flags) {
		return nil, errors.New("los permisos preparados no incluyen a esta cuenta")
	}
	return acl, nil
}

// replaceACL pone la lista nueva y prueba que se puede seguir trabajando; si no, deja la de antes.
func replaceACL(path string, before permissions, acl *windows.ACL, try func() error) error {
	if err := setACL(path, acl, true); err != nil {
		return fmt.Errorf("cambiar los permisos: %w", err)
	}
	if err := try(); err != nil {
		return errors.Join(fmt.Errorf("con los permisos nuevos no se podía trabajar y se dejaron los de antes: %w", err),
			setACL(path, before.acl, before.protected))
	}
	return nil
}

func setACL(path string, acl *windows.ACL, protected bool) error {
	var info windows.SECURITY_INFORMATION = windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	if protected {
		info = windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, info, nil, nil, acl, nil)
}

func setACLHandle(h windows.Handle, acl *windows.ACL, protected bool) error {
	var info windows.SECURITY_INFORMATION = windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	if protected {
		info = windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	return windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, info, nil, nil, acl, nil)
}

// tryDir crea, lee y borra un archivo dentro de la carpeta.
func tryDir(dir string) error {
	f, err := os.CreateTemp(dir, ".prueba-*")
	if err != nil {
		return err
	}
	_, err = f.WriteString("colmena")
	err = errors.Join(err, f.Close())
	if err == nil {
		_, err = os.ReadFile(f.Name())
	}
	if err == nil {
		_, err = os.ReadDir(dir)
	}
	return errors.Join(err, os.Remove(f.Name()))
}

func tryFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return f.Close()
}
