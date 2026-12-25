# Identité visuelle MiniCloud

Logo principal : un cloud blanc contenant un **M** encre foncée sur une tuile
arrondie dégradée teal → sky, cohérent avec la palette du portail.

## Fichiers

- `minicloud-logo.svg` : logo vectoriel source (viewBox 512×512, coins
  arrondis, dégradé et formes vectorielles).
- `minicloud-logo.png` : PNG 512×512.
- `minicloud-logo.ico` : icône Windows/multiplateforme **7 tailles** :
  `16, 24, 32, 48, 64, 128, 256` px.
  - 16 à 128 px : DIB 32 bits avec canal alpha et masque AND ;
  - 256 px : PNG 32 bits compressé (format ICO moderne).
- `png/minicloud-<taille>.png` : tailles prêtes à l'emploi :
  `16, 24, 32, 48, 64, 128, 180, 192, 256, 512, 1024` px.
  - `16` / `32` : favicons classiques ;
  - `24` / `48` : barres d'outils et menus ;
  - `64` / `128` : fichiers et applications ;
  - `180` : `apple-touch-icon` iOS ;
  - `192` / `512` : icônes PWA/Android ;
  - `1024` : master haute résolution.

## Intégration portail

Les fichiers suivants sont installés dans `portal/static/` :

- `favicon.svg`, `favicon.ico`, `apple-touch-icon.png`, `icon-192.png`,
  `icon-512.png`, `manifest.webmanifest`.

## Palette

| Rôle | Couleur |
| --- | --- |
| Dégradé haut-gauche | `#5eead4` |
| Dégradé milieu | `#2dd4bf` |
| Dégradé bas-droite | `#38bdf8` |
| Cloud | `#f7fffe` |
| Encre / MC | `#062b28` |
| Fond sombre portail | `#0b1220` |

## Règles d'usage

- Conserver une marge minimale autour de l'icône et ne pas déformer le carré.
- Utiliser `favicon.svg` sur le web moderne et `favicon.ico` comme repli.
- Le monogramme **MC** reste lisible jusqu'à 16 px ; en dessous, ne pas réduire.
