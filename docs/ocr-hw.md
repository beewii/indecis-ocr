# Plan : lire le manuscrit dans indecis-ocr

## Contexte

indecis-ocr lit l'imprimé : le recognizer v8 (1 M param., CTC, lignes de 32 px) et le détecteur v11 ont été entraînés sur des documents administratifs imprimés. Le manuscrit est explicitement hors de portée ([ocr.md](ocr.md), section Omni Parse Bench ; [demo/README.md](../demo/README.md)). La cible : **les documents modernes mixtes**, c'est-à-dire des formulaires remplis à la main, des annotations, des courriers manuscrits et des chèques, sur des pages qui mêlent imprimé et manuscrit, en PDF scanné ou en photo.

Choix :

- **Pas de nouveau dépôt.** Le travail se fait dans `beewii/indecis-ocr`, sur une branche `feat/handwriting`. De toute façon, `internal/linerec` et `internal/linedet` ne sont pas importables d'un autre module.
- **Données d'entraînement libres uniquement** : CC BY, CC BY-SA (déjà accepté pour HierText), CC0, ODC-BY, Licence Ouverte, plus du synthétique. Le code est sous MIT et les poids sont versionnés dans `demo/models/`. Un modèle entraîné sur IAM ou RIMES (recherche non commerciale) ne pourrait pas être publié sous MIT. **IAM et RIMES ne servent qu'à l'évaluation locale**, comme SROIE aujourd'hui ([ocr-data.md](ocr-data.md)).

## Approche : un modèle unifié d'abord

On entraîne un recognizer **v9 qui lit l'imprimé ET le manuscrit**, sans routage par ligne. Sur une page mixte, c'est bien plus simple : pas de classifieur imprimé/manuscrit, pas de deuxième modèle à charger, et rien ne change dans le WASM.

Point de décision à la fin de la phase 2 : si l'imprimé régresse de plus de 0,1 point de CER (HAL, CORD, SROIE, vieux imprimés) ou si le manuscrit plafonne, on passe à un modèle `rec-hw` séparé avec routage par ligne.

### Phase 0 : mesurer l'écart (sans toucher au modèle)

- Jeux d'évaluation manuscrits, ajoutés dans [ocr-data.md](ocr-data.md) avec leur licence :
  - **libres** : lignes manuscrites du split de validation de HierText ; GNHK (notes photographiées, anglais ; licence à vérifier) ; un jeu français libre du catalogue HTR-United, le plus récent possible (Lectaurep, POPP ; licences à vérifier) ;
  - **locaux uniquement** : RIMES (courriers français, la cible exacte) et IAM ;
  - **le plus utile** : 300 à 500 lignes de vrais documents beewii, annotées à la main, jamais versionnées.
- `tools/bench/opb_compare.py` exclut déjà le tag `handwriting` : on ajoute une tranche « handwriting » pour mesurer Omni Parse Bench sur ces pages.
- Mesurer v8 et le détecteur v11 : CER ligne (`indecis-ocr eval -by source`) et F1 du détecteur (`eval-det`).

**Fait** (chiffres dans [ocr.md](ocr.md), section Handwriting ; jeux et commandes dans [ocr-data.md](ocr-data.md)) :

- Licences vérifiées : GNHK, CREMMA, Lectaurep, POPP et Copiste d'un jour sont sous CC BY 4.0. Le site de GNHK ne propose plus le téléchargement : on prend l'archive d'origine (juin 2021) sur un miroir Hugging Face.
- Jeu français libre réservé à l'évaluation : **CREMMA Wikipedia** (2022-2023, 168 scripteurs, 1 888 lignes), plus CREMMA-MSS-20 (lettre de 1921, brouillons de Badinter). Pour la phase 1, on garde pour l'entraînement les autres jeux HTR-United : Copiste d'un jour (BAnQ, 2024, environ 7 000 lignes), Lectaurep, POPP, Moonshines, Peraire.
- Convertisseurs : `hiertext_lines.py -hw`, `gnhk_lines.py`, `alto_lines.py -cremma` (conventions CREMMA), `parquet_lines.py` (RIMES et IAM de Teklia, `-detok` pour IAM).
- Jeu beewii : `tools/bench/annotate_lines.py` pré-lit les documents avec v8/v11 et produit une page HTML locale où l'on corrige chaque ligne, la marque manuscrite ou imprimée, et ajoute à la souris les lignes que le détecteur a ratées. **Reste à annoter** les 300 à 500 lignes.
- Omni Parse Bench : 209 pages, 795 tests texte tagués handwriting. Les prédictions de v8/v11 sont faites ; il reste à les noter avec `opb grade`. Sur cette tranche, les moteurs publiés obtiennent : Tesseract 1,8, Indra 26,4, PaddleOCR-VL 41,1, Surya OCR 2 49,7, olmOCR-2 63,5, chandra-ocr-2 68,6.

Constats :

- Le recognizer v8 est à 39-69 % de CER selon le jeu (RIMES 40,8 %, CREMMA Wikipedia 55,1 %), contre 0,3 à 9 % sur l'imprimé. Le modèle de langue fait gagner 1,5 à 4,5 points.
- Le détecteur v11 coupe les lignes manuscrites à leurs grands blancs : sur GNHK, F1 0,42, et la plupart des boîtes en trop sont des morceaux de vraies lignes. La phase 3 (détecteur v12, `splitBoxGutters`) est donc nécessaire, pas optionnelle.
- Inclinaison : sur GNHK, 505 lignes manuscrites lisibles sur 1 918 penchent de plus de 3°, et peu de pages ont toutes leurs lignes à moins de 5° (81 sur 172 pour GNHK, 12 seulement pour HierText). La boîte par ligne redressée (phase 3) concerne donc une bonne part du manuscrit photographié.
- Orientation EXIF : le lecteur Go l'ignore, et un tiers des photos GNHK en ont une. À traiter en phase 3 pour les photos de téléphone (`ocr.ReadImage`).

### Phase 1 : données d'entraînement

- **HierText manuscrit** : `tools/ocrsynth/hiertext_lines.py` jette aujourd'hui `l["handwritten"]`. On ajoute une option qui écrit ces lignes à part (`source: hiertext-hw`).
- **HTR-United (ALTO)** : on réutilise `tools/ocrsynth/alto_lines.py` sur les corpus français libres et récents (fin XIXe-XXe : registres, recensements, répertoires notariaux). L'écriture est ancienne, mais c'est de la cursive française.
- **GNHK** si la licence le permet : nouveau script `tools/ocrsynth/gnhk_lines.py`, sur le modèle de `cord_lines.py`.
- **Synthétique manuscrit** (`tools/ocrsynth/render.go`, nouvelle option `-hand <share>`) :
  - plus de polices manuscrites OFL (Google Fonts : Caveat, Kalam, Patrick Hand, Indie Flower, Homemade Apple…) en plus des 27 polices « script » de v6 (`fonts.go`) ;
  - variation par glyphe : échelle, décalage de ligne de base, inclinaison, épaisseur, espacement irrégulier ;
  - déformation élastique de la ligne et ligne de base ondulée, l'augmentation standard en HTR ;
  - encres bleue et noire passées en gris, stylo bille ou feutre, lignes de cahier, fond de formulaire ;
  - textes : on garde les textes admin et Wikipédia FR, plus des champs typiques de formulaires (noms, adresses, dates écrites à la main, montants, numéros).
- **Pages mixtes synthétiques** (`tools/ocrsynth/page.go`, `-pages -hand`) : formulaires imprimés (cases, lignes pointillées, tableaux) remplis à la main, annotations en marge, signatures (zones ignorées via `PageSample.Ignore`). Elles servent au détecteur et donnent aussi des lignes.

### Phase 2 : le recognizer

Étapes mesurées une par une, chacune avec un commit et ses chiffres dans [ocr.md](ocr.md) :

1. **Fine-tuning de v8** (`train -init v8 -mix`) : environ 30 % de manuscrit (réel et synthétique) et 70 % du mélange imprimé de v8, pour ne pas oublier l'imprimé. C'est la base de référence la moins chère.
2. **Hauteur 48 ou 64 px** (`linerec.Config.Height`, déjà paramétrable : `StemIn [L, Height·Stride]`). Les hampes et jambages de la cursive sont écrasés à 32 px. Impossible de repartir de v8, le stem change : entraînement depuis zéro sur le mélange complet. Il faut vérifier que les tests de parité et de backward passent avec `Height≠32` (`internal/linerec/*_test.go`, oracle `tools/oracle/ocr_rec.py`), et suivre la latence.
3. **Capacité** si nécessaire : dim 160-192, 12-14 blocs, noyau plus grand. Un BiLSTM n'est à envisager qu'en dernier recours : il faudrait l'écrire à la main, forward et backward, et vérifier sa parité.

Le modèle de langue v4 aide probablement plus sur le manuscrit que sur l'imprimé. On ré-ajuste son poids et le seuil « ligne incertaine » sur un jeu manuscrit réservé.

**Étape 1, premier essai** (chiffres dans [ocr.md](ocr.md), section Handwriting ; modèles `hw-b`, `hw-c`, `hw-d` sous `~/.cache/indecis/runs`, non versionnés) :

- Mélange : 35 % OpenHand-Synth (manuscrit synthétique, CC BY 4.0, 15 langues dont le français ; `tools/ocrsynth/openhand_lines.py`), 30 % HierText manuscrit, 15 % GNHK, 20 % d'imprimé (HierText et polices cursives de v6). C'est l'inverse des proportions prévues ci-dessus : l'essai visait d'abord à savoir jusqu'où le manuscrit pouvait descendre. Les jeux HTR-United de la phase 1 n'y sont pas encore.
- Résultat : de 39-55 % à 23-39 % de CER selon le jeu, en 40 000 pas depuis v8. GNHK 23,3 %, RIMES 22,6 %, CREMMA Wikipedia 39,3 %. C'est encore loin d'être utilisable.
- **Le modèle mémorise les scripteurs** : sur GNHK, 4,8 % sur les lignes vues contre 23 % sur le test. Cinq fois plus de synthétique ne donne qu'un point. Le levier est le nombre d'écritures réelles (jeux HTR-United, lignes penchées redressées), avant la hauteur de ligne ou la capacité.
- **Augmentation à l'entraînement** (`indecis-ocr train -augment 0.7`, `ocr.NewAugmentSource`) : chaque ligne est redessinée comme une autre main l'écrirait (inclinaison, largeur, hauteur, pente, ligne de base ondulée, rythme inégal, trait plus gras ou plus fin). Elle fait gagner 2 à 5 points et l'entraînement continue de progresser là où il plafonnait. Elle s'applique aux lignes réelles comme aux synthétiques, sans passer par `ocrsynth -hand`.
- **Imprimé** : mesuré seulement sur les lignes imprimées des photos HierText qui portent du manuscrit (17,9 % avant, 16,2 % après). Le critère de 0,1 point sur HAL, CORD, SROIE et les vieux imprimés reste à vérifier, avec la part d'imprimé prévue (70 %).
- Modèle de langue : plus fort que sur l'imprimé (`-lm-alpha 0.4 -lm-gate 1.01 -lm-beam 8`), un point et demi de mieux sur 400 lignes de validation de RIMES.

**Étape 1, second essai : les proportions du plan** (modèles `hw-e`, `hw-f`, `hw-g`) :

- Mélange : 70 % de l'imprimé de v8 (son synthétique, 22 à 25 % de ses lignes réelles) et 30 % de manuscrit, seul déformé (`-mix 'patterns=share@0.7'`). Validation mixte : HierText manuscrit et 2 000 lignes imprimées (CORD et HAL anglais, splits de développement).
- `hw-e` (30 000 pas depuis v8) : le manuscrit garde l'essentiel du gain (GNHK 26,1 %, RIMES 25,4 %), l'imprimé revient à moins de 0,1 point de v8, sauf CORD (1,65 % à 2,56 %) : ses tickets, un shard parmi les lignes réelles, n'étaient presque plus tirés.
- `hw-f` (20 000 pas de plus, CORD à 5 %) : CORD 1,59 %, SROIE 2,73 %. CREMMA Wikipedia ne bouge pas (40,3 %).
- `hw-g` (15 000 pas de plus, 7 % de Copiste d'un jour, taux d'apprentissage divisé par deux) : CREMMA Wikipedia 28,5 %, RIMES 18,1 %, et les cinq jeux imprimés dans le critère (HAL anglais à la limite : 0,33 % à 0,43 %).
- **Décision** : un seul modèle suffit à ce stade, pas de `rec-hw` séparé. Le levier reste le nombre de scripteurs réels : Lectaurep, POPP, Moonshines, Peraire, et les lignes beewii à annoter.
- Réserve : CREMMA Wikipedia suit le même protocole que Copiste d'un jour (résumés Wikipédia recopiés). RIMES est le chiffre le plus sûr.
- **Recognizer v9** (modèle `hw-h`, release v0.3.0) : le mélange de `hw-g` en une seule passe de 50 000 pas depuis v8, avec la déformation corrigée. GNHK 24,4 %, RIMES 17,9 %, CREMMA Wikipedia 26,2 %, HierText manuscrit 24,2 % ; imprimé à moins de 0,1 point de v8 sur les cinq jeux (HAL anglais 0,33 % à 0,39 %). C'est le reconnaisseur publié.

### Phase 3 : le détecteur et le pipeline

- Le détecteur v12 continue v11 avec les pages HierText qui contiennent du manuscrit et les pages mixtes synthétiques. Il garde la dégradation photocopie.
- Lignes manuscrites inclinées ou courbes : le seuil de `ocr.Deskew` est global à la page. Sur les échecs mesurés, on essaie d'abord une boîte par ligne redressée selon sa propre pente. Le découpage polygonal ou par ligne de base ne vient que si les chiffres l'imposent.
- `splitBoxGutters` et `SplitLines` coupent aux grands blancs, que le manuscrit espace irrégulièrement : on revérifie sur les pages mixtes.
- Entrées : PDF scannés et images sont déjà gérés. Pour les fichiers Word, il faudrait extraire les images d'un DOCX (zip `word/media/`) dans `cmd/indecis-ocr`. C'est un petit ajout optionnel, à confirmer.

### Phase 4 : livraison

- Les nouveaux poids vont dans `demo/models/` si v9 ne régresse pas sur l'imprimé.
- On met à jour README, [ocr.md](ocr.md) et [ocr-data.md](ocr-data.md), et on retire la mention « pas d'écriture manuscrite » de `demo/README.md`.

## Fichiers principaux

- `tools/ocrsynth/hiertext_lines.py`, `alto_lines.py` (réutilisé), nouveau `gnhk_lines.py`
- `tools/ocrsynth/render.go`, `fonts.go`, `page.go`, `main.go` (options `-hand`)
- `internal/linerec/` (tests avec `Height≠32`), `tools/oracle/ocr_rec.py`
- `cmd/indecis-ocr/ocr.go` (configs de modèle plus grandes, au lieu du seul `linerec.Base`)
- `tools/bench/opb_compare.py` (tranche handwriting)
- `docs/ocr.md`, `docs/ocr-data.md`, `demo/README.md`

## Vérification

- `make test`, `make test-wasm` et `make fixtures` si l'oracle change.
- `ocrsynth -hand -preview 50` : revue visuelle des lignes synthétiques.
- `indecis-ocr eval -model rec-v9 -data <jeux> -by source` :
  - CER manuscrit (HierText-hw, HTR-United, RIMES/IAM en local, jeu beewii) comparé à v8 ;
  - **aucune régression de plus de 0,1 point** sur HAL FR/EN, CORD, SROIE et les vieux imprimés.
- `eval-det` sur les pages manuscrites et mixtes : F1 et CER de bout en bout.
- Omni Parse Bench : tranche handwriting, plus toutes les tranches existantes inchangées ou meilleures.
- `indecis-ocr page` sur quelques vrais formulaires remplis à la main, et lecture dans la démo web.
