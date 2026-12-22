package account

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

// Owner identifie le compte Unix propriétaire des fichiers générés par les
// conteneurs et des volumes persistants.
type Owner struct {
	User  string
	Group string
	UID   int
	GID   int
}

func lookupUID(value string) (int, error) {
	if n, err := strconv.Atoi(value); err == nil && n >= 0 {
		return n, nil
	}
	u, err := user.Lookup(value)
	if err != nil {
		return 0, fmt.Errorf("compte Unix %q introuvable: %w", value, err)
	}
	return strconv.Atoi(u.Uid)
}

func lookupGID(value string) (int, error) {
	if n, err := strconv.Atoi(value); err == nil && n >= 0 {
		return n, nil
	}
	g, err := user.LookupGroup(value)
	if err != nil {
		return 0, fmt.Errorf("groupe Unix %q introuvable: %w", value, err)
	}
	return strconv.Atoi(g.Gid)
}

// Current retourne le compte effectif du processus courant.
func Current() (Owner, error) {
	uid, gid := os.Geteuid(), os.Getegid()
	o := Owner{User: strconv.Itoa(uid), Group: strconv.Itoa(gid), UID: uid, GID: gid}
	if u, err := user.LookupId(strconv.Itoa(uid)); err == nil {
		o.User = u.Username
		if g, gerr := user.LookupGroupId(strconv.Itoa(gid)); gerr == nil {
			o.Group = g.Name
		}
	}
	return o, nil
}

// Resolve résout un compte utilisateur/groupe (nom ou UID/GID numérique).
// Un utilisateur vide désigne le compte effectif courant ; un groupe vide
// désigne le groupe primaire de l'utilisateur.
func Resolve(userName, groupName string) (Owner, error) {
	userName = strings.TrimSpace(userName)
	groupName = strings.TrimSpace(groupName)
	if userName == "" && groupName == "" {
		return Current()
	}
	if userName == "" {
		cur, err := Current()
		if err != nil {
			return Owner{}, err
		}
		userName = cur.User
	}
	uid, err := lookupUID(userName)
	if err != nil {
		return Owner{}, err
	}
	var gid int
	if groupName == "" {
		if n, nerr := strconv.Atoi(userName); nerr == nil {
			u, uerr := user.LookupId(strconv.Itoa(n))
			if uerr != nil {
				return Owner{}, fmt.Errorf("compte Unix %q introuvable: %w", userName, uerr)
			}
			gid, err = strconv.Atoi(u.Gid)
		} else {
			u, uerr := user.Lookup(userName)
			if uerr != nil {
				return Owner{}, fmt.Errorf("compte Unix %q introuvable: %w", userName, uerr)
			}
			gid, err = strconv.Atoi(u.Gid)
		}
		if err != nil {
			return Owner{}, err
		}
	} else {
		gid, err = lookupGID(groupName)
		if err != nil {
			return Owner{}, err
		}
	}
	o := Owner{User: userName, Group: groupName, UID: uid, GID: gid}
	if u, err := user.LookupId(strconv.Itoa(uid)); err == nil {
		o.User = u.Username
	}
	if g, err := user.LookupGroupId(strconv.Itoa(gid)); err == nil {
		o.Group = g.Name
	}
	return o, nil
}

func owned(path string, owner Owner) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	uid, gid, ok := fileOwner(info)
	return ok && uid == owner.UID && gid == owner.GID, nil
}

// EnsureOwned attribue récursivement le propriétaire à root si nécessaire.
// Quand la racine appartient déjà au compte cible, le parcours est évité pour
// ne pas coûter cher sur de gros volumes de données.
func EnsureOwned(root string, owner Owner) error {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	ok, err := owned(root, owner)
	if err == nil && ok {
		return nil
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return ChownTree(root, owner)
}

// ChownTree change récursivement le propriétaire de root et de ses enfants.
func ChownTree(root string, owner Owner) error {
	if _, err := os.Lstat(root); os.IsNotExist(err) {
		return nil
	}
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err := os.Lchown(path, owner.UID, owner.GID); err != nil {
			return err
		}
		return nil
	})
}

// Owns indique si path appartient déjà au compte owner.
func Owns(path string, owner Owner) bool {
	ok, err := owned(path, owner)
	return err == nil && ok
}
