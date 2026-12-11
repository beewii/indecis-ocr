# indecis-ocr

Un démonstrateur de lecture de pages (OCR) : on dépose une image, une page scannée, une capture ou une photo, il en trouve les lignes, les encadre sur l'image, les lit et rend le texte en paragraphes. Tout tourne sur la machine, sur le processeur, en Go pur : l'image n'est envoyée nulle part et n'est pas conservée.

```bash
make run    # compile et démarre sur http://127.0.0.1:8074
make serve  # la version tout navigateur, sur http://127.0.0.1:8076
```

La version tout navigateur est publiée sur GitHub Pages, https://beewii.github.io/indecis-ocr/, à chaque poussée sur `main` (`.github/workflows/pages.yml`). Ses modèles viennent de la *release* nommée par `MODEL_RELEASE` dans ce workflow, vérifiés d'après son `SHA256SUMS`.

## Les modèles

Trois fichiers, produits par la bibliothèque de ce dépôt (voir [`docs/ocr.md`](../docs/ocr.md)) :

| | Rôle | Taille |
| --- | --- | --- |
| `det/` | détecteur de lignes, 91 000 paramètres | 0,4 Mo |
| `rec/` | reconnaisseur de lignes, 1,1 million de paramètres, 680 caractères | 4,5 Mo |
| `lm.bin` | modèle de langue par caractères (6-grammes : français, anglais, tickets, 39 autres langues), facultatif | 66 Mo |

`make models` les rassemble dans `models/`, depuis les dossiers donnés par `DET`, `REC` et `LM` (par défaut, ceux des entraînements dans `~/.cache/indecis`). Sans `lm.bin`, la case « Modèle de langue » est désactivée.

## Fonctionnement

La page décode l'image elle-même (tout format que lit le navigateur, dans son orientation EXIF) et n'envoie que ses niveaux de gris. Une page scannée de travers ou à l'envers est d'abord remise à l'endroit (le sens où le reconnaisseur lit le plus sûrement ses lignes ; case « Pages de travers ou à l'envers », cochée par défaut avec le serveur, pas dans le navigateur où elle coûte jusqu'à quatre lectures), une page inclinée (jusqu'à 8°) redressée ; ses lignes sont encadrées ensuite selon son sens et sa pente sur l'image d'origine. Le détecteur trouve les lignes sur la page réduite à 1 024 pixels de grand côté, le reconnaisseur lit chacune à sa résolution d'origine, puis les lignes sont mises dans l'ordre de lecture (colonnes, puis blocs de haut en bas ; un tableau ou un ticket ligne par ligne) et regroupées en paragraphes, les mots coupés en fin de ligne recollés.

Un PDF se lit page par page (un numéro de page à choisir). La page le rend avec [pdf.js](https://mozilla.github.io/pdf.js/) (chargé à la demande depuis cdnjs) pour l'afficher, et envoie le fichier avec l'image : quand la page porte une couche texte saine, celle d'un PDF produit par un traitement de texte ou LaTeX, son texte est lu dans le fichier (`ocr.PDF`, en Go pur, sans erreur de reconnaissance, en 0,1 à 0,4 s), seul le texte des images de la page est lu sur l'image. Une page sans couche texte (un scan), avec la couche invisible d'un OCR posé sur un scan, avec des polices sans correspondance avec les caractères ou un texte sans encre sous lui, est lue sur son image, et la page dit pourquoi.

Avec la case « Formules mathématiques », les formules de la couche texte sont récrites en LaTeX entre `$` (`ocr.PDF.Math`). Il n'y a pas de modèle : la place, la taille et la police de chaque symbole, et les traits des fractions et des racines, donnent les fractions, racines, indices et exposants, accents, bornes des grands opérateurs, matrices et formules sur plusieurs lignes. La page les affiche avec [KaTeX](https://katex.org/), chargé à la demande depuis cdnjs ; le LaTeX de chaque formule est dans son infobulle et dans le texte copié ou téléchargé. Sur les pages arXiv d'Omni Parse Bench, 84,9 % des formules attendues sont retrouvées (Indra OCR : 62,0 %). Un scan, ou une image, n'a pas de couche texte : ses formules ne sont pas lues.

Chaque ligne porte une confiance : la plus faible probabilité parmi les caractères lus. Sur l'image, une ligne lue avec assurance est encadrée en bleu, une ligne hésitante en orange, une ligne incertaine en rouge ; un clic sur un cadre montre la ligne lue, un clic sur une ligne de la liste la montre sur l'image. Le modèle de langue relit les lignes dont un caractère est sous 90 % de confiance.

L'onglet « Markdown » montre la page mise en forme, rendue (avec [marked](https://marked.js.org/), chargé à la demande depuis cdnjs) ou en source : titres, listes, tableaux, gras, italique et code d'après les polices de la couche texte, formules en LaTeX, figures extraites du PDF à leur place dans l'ordre de lecture. Le bouton « Tout le document en Markdown » lit toutes les pages d'un PDF et les met en forme ensemble : les en-têtes et pieds de page répétés et les numéros de page sont retirés, un paragraphe coupé par une page ou une note de bas de page est recollé. « Télécharger .zip » enregistre le document (`nom.md`) et ses figures (`images/`), « Télécharger .md » le document seul quand il n'a pas de figure.

L'onglet « JSON » montre la lecture telle que « Télécharger .json » l'enregistre :

```json
{
  "file": "formules.pdf", "page": 1, "pixels_per_point": 2.7778,
  "width": 1653, "height": 2339, "source": "text", "angle": 0, "turns": 0,
  "lines": [
    {"text": "We show that $\\sigma^{\\prime}$ is bijective…", "confidence": 1,
     "box": [190.7, 156.7, 1496.2, 195.8], "quad": [190.7, 156.7, 1496.2, 156.7, 1496.2, 195.8, 190.7, 195.8]}
  ],
  "paragraphs": ["…"]
}
```

Les coordonnées sont en pixels de l'image lue, origine en haut à gauche, au dixième de pixel. `box` est le rectangle x0, y0, x1, y1 qui entoure la ligne ; `quad` ses quatre coins dans le sens des aiguilles d'une montre depuis le haut à gauche, inclinés comme la ligne quand la page a été redressée (`angle`, en degrés) ou tournée (`turns`, en quarts de tour). Pour un PDF, la page est rendue à 200 dpi : une coordonnée divisée par `pixels_per_point` donne des points PDF, depuis le coin haut gauche de la page. Pour une image réduite avant la lecture (plus de 25 mégapixels), `scale` est le rapport de l'image lue à l'originale ; il vaut 1 sinon. `source` vaut `text` pour une page lue dans la couche texte d'un PDF, `ocr` pour une page lue sur son image.

Les taux d'erreur, comparés à ceux d'[Indra OCR](https://github.com/datalab-to/indra) sur les mêmes lignes, sont dans `docs/ocr.md` d'indecis : sur des PDF scientifiques, de 0,3 % (anglais) à 0,6 % (français) des caractères ; sur des tickets photographiés, 1,7 % (Indra : 5,9 %) ; sur des imprimés français anciens, 2,4 % (Indra : 4,0 %) ; sur du texte photographié (enseignes, emballages, affiches), 9,2 % (Indra : 12,0 %). Le reconnaisseur lit 680 caractères : les alphabets latins d'une quarantaine de langues, vietnamien compris, le grec et le cyrillique.

## Version tout navigateur

`make wasm` produit dans `dist/` la même page, avec la même lecture compilée en WebAssembly : l'image ne quitte pas le navigateur. `dist/` ne contient que des fichiers statiques, à servir avec n'importe quel serveur web.

- Le détecteur et le reconnaisseur (5 Mo) sont téléchargés au premier chargement de la page ; le modèle de langue (66 Mo) seulement quand on coche sa case. Tous restent dans le cache du navigateur tant que leur version ne change pas. Ce cache demande https ou localhost, et le navigateur peut le refuser faute de place : les modèles sont alors téléchargés à chaque visite.
- Le calcul tourne dans un Web Worker, sur un seul cœur : le WebAssembly de Go n'a pas de threads.
- Le panneau « Ce navigateur » indique si le calcul profite des instructions vectorielles du processeur, par WebAssembly SIMD (128 bits). Sans elles, la page charge un second module compilé sans SIMD, bien plus lent.

Durées de lecture des images de `samples/` (Core Ultra 7 265U) :

| Image | Lignes | Serveur | Chromium, SIMD | Chromium, sans SIMD |
| --- | --- | --- | --- | --- |
| Article (1 241 × 1 754) | 62 | 0,3 s | 3,4 s | 24,9 s |
| Ticket photographié (1 108 × 1 478) | 8 | 0,2 s | 1,3 s | 3,1 s |
| Imprimé de 1910 (1 367 × 2 000) | 132 | 0,2 s | 7,1 s | 35,9 s |
| PDF avec formules, couche texte | 41 | 0,1 s | 0,5 s | |

Le serveur lit en int8 et en parallèle sur tous les cœurs ; le navigateur, en int8 sur un cœur.

## Limites

- L'imprimé d'abord : l'écriture manuscrite est lue avec un caractère faux sur quatre à six (reconnaisseur v9), et ses lignes ne sont pas toujours trouvées. Pas de texte vertical ni de page tournée.
- Les formules mathématiques seulement dans la couche texte d'un PDF né numérique, pas sur une image. Les matrices et les `cases` dont les lignes portent du texte sont mal reconstruites.
- Les écritures latines et grecque ; pas de cyrillique, d'arabe, d'écritures asiatiques.
- Un tableau est rendu en cellules, en Markdown, d'après ses filets (une grille, ou des filets horizontaux au-dessus et au-dessous de l'en-tête et du corps), ou sans filets d'après l'alignement de ses cellules, rangée après rangée ; ce dernier cas est le moins sûr : un graphique ou un schéma plein de texte peut encore passer pour un tableau, un tableau aux cellules longues pour du texte. Les cellules fusionnées ne sont pas reproduites : leur texte va dans la première. Sans traits verticaux, deux colonnes sont séparées par un blanc d'au moins 2,5 espaces entre mots, mesurées sur le texte de la page lui-même : la règle vaut quelle que soit la police (une espace de Courier est plus de deux fois plus large qu'une de Helvetica), son interlettrage ou la résolution d'une image. Le réglage « Colonnes des tableaux sans filets » l'abaisse pour un tableur exporté sans bordures, dont les cellules se touchent presque (« serrées » : 1,8 espace, « très serrées » : 1,4), ou le relève quand du texte courant est coupé à tort en colonnes (« larges » : 4).
- Sur une image ou un scan, sans polices, les titres viennent de la hauteur des lignes et de leur graisse, mesurée sur l'image (une ligne, un mot qui se détache de sa ligne) ; l'italique n'est pas reconnu. Les figures trouvées sur l'image (photographies, graphiques, cartes, et graphiques vectoriels d'un PDF, sur la page rendue) sont découpées en gris ; un graphique fait de plusieurs panneaux peut sortir en plusieurs figures.
- La confiance repère les lignes douteuses, sans garantir les autres : un contrôle reste nécessaire pour un texte qui compte.

## Documents de démonstration

- `article.jpg` : Michel Bartoli, « Du XIIIe au XXIe siècle, histoire de la biodiversité d'une petite forêt tarnaise, le bois de Gabor », *Carnets natures*, 2023, [hal-04376570](https://hal.science/hal-04376570), CC BY 4.0, première page de l'article rendue en niveaux de gris.
- `ticket.jpg` : ticket du jeu de données [CORD](https://github.com/clovaai/cord) (Clova AI), CC BY 4.0, en niveaux de gris.
- `brevets-1910.jpg` : page 9 de l'*Argus des brevets d'invention* (1910), du corpus [TNAH-2021-ArgusDesBrevets](https://github.com/PSL-Chartes-HTR-Students/TNAH-2021-ArgusDesBrevets) des élèves du master TNAH de l'École nationale des chartes, CC BY 4.0, réduite.
- `formules.pdf` : page 7 de Gabor P. Nagy, « On the minimum Hamming distance between vectorial Boolean and affine functions », 2025, [arXiv:2503.03905](https://arxiv.org/abs/2503.03905), CC BY 4.0 ; `formules.jpg` en est la vignette.

## Licence

Le code de ce démonstrateur est sous AGPL-3.0 (`LICENSE.md`) : qui le modifie et l'offre en service sur un réseau doit en donner les sources à ses utilisateurs. La bibliothèque indecis, à laquelle il est lié, est sous licence MIT, compatible.

Les modèles (`det/`, `rec/`, `lm.bin`) sont diffusés sous [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/) : les modèles qui en dérivent, réentraînés ou modifiés, doivent l'être sous la même licence. C'est aussi celle de Wikipédia, dont le texte a servi à entraîner le modèle de langue.

Les documents de `samples/` gardent leur licence d'origine (CC BY 4.0, voir plus haut).
