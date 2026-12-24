# Spec : Supervision des nœuds Data Plane (support du mode decoupled) — v3.0 FINALE

**Version** : 3.0 (finale post-revue) · **Date** : 2026-10-11 · **Statut** : Validée pour implémentation · **Périmètre** : backend Go (`api/`) + frontend React (`src/`) + tests
**Amendé** : 2026-11-27 · **Retrait de la supervision des backends** (décision produit — voir « Changements post-v3.0 » et §3.6)
**Amendé** : 2026-12-02 · **Alignement sur le code** : lecture du cluster par instance, test de route sur un nœud, `cluster_reason`, cache d'un nœud désactivé, champs non prévus (voir « Changements post-v3.0 »)

Cette version reprend la spec v2.1 et intègre **tous les points valides de la revue technique du 2026-10-09**. Les corrections majeures portent sur : l'alignement avec les champs existants (`control_api_url`, `gateway_url`), la séparation des états CP/cluster via `cluster_health`, le RBAC verrouillé à `super_admin`, la sémantique durcie de `critical`, le calcul serveur du rappel de désactivation, et la validation des contraintes réseau (loopback, e2e).

## Changements v3.0 vs v2.1 (intégration de la revue)

| Sujet | Changement | Justification |
| --- | --- | --- |
| **Champs Instance existants** | Clarification : `instance.control_api_url` pointe le CP en mode decoupled ; `instance.gateway_url` reste le load balancer ou un DP représentatif (pas le CP). Santé des upstreams agrégée depuis les DPs | La revue §1 : ces champs existent déjà et sont utilisés |
| **Statut Instance vs Cluster** | Nouveau champ **`cluster_health`** séparé de `instance.status`. L'enum de statut Instance reste `Connected\|Disconnected\|Unknown` (inchangé). `cluster_health` est `healthy\|degraded\|critical\|unknown\|absent` | Revue §4 : éviter de casser l'enum existant et `healthReason` (#340) |
| **RBAC verrouillé** | Les nœuds requièrent **`super_admin` uniquement** (lecture comme écriture). Plus de question ouverte ni d'hypothèse `instance_admin+` | Revue §2 : `UpdateInstance` refuse tout autre rôle (`handlers/instance.go:343`) |
| **Emplacement UI** | L'onglet Nodes reste sous `/instances/:id/nodes` mais **accessible en lecture seule via Overview** pour tous les rôles. Un viewer ne voit jamais l'onglet Nodes (page `SUPER_ADMIN_ONLY`) mais voit les nœuds dans l'Overview de l'instance | Revue §2 : `/instances` est `SUPER_ADMIN_ONLY`, un viewer n'y accède jamais |
| **Sémantique `critical` durcie** | `critical` = aucun nœud dont **le canal trafic est `up`** (pas seulement "aucun nœud healthy"). Un nœud sans `gateway_url` retombe sur son état global (`healthy` suffit) | Revue §5 : résout la contradiction `degraded` (control down, gateway up) vs `critical` |
| **`config.state` par type** | Chaque nœud expose un état **par type de ressource** (`routes`, `services`, `upstreams`), avec règle de cumul pour l'état global du nœud : `drift > drift_pending > too_large > unknown > na > in_sync` | Revue §6 : clarification demandée |
| **Champs toujours émis** | `node_disabled_count` est émis dès qu'il est > 0, même si `node_count=0` (tous désactivés) | Revue §7 : cohérence avec "0 nœud actif · N désactivés" |
| **Rappel de désactivation** | Nouveau booléen **`disabled_reminder`** calculé côté serveur (>= seuil). Le frontend n'a plus à tester avec une fausse date | Revue §8 : logique backend, pas frontend |
| **404 vs 409** | Test de route sur nœud désactivé : **409 `node_disabled`** (plus de 404) | Revue §9 : le nœud existe |
| **Référence CP prioritaire** | La comparaison des empreintes nœuds avec l'Admin API du CP (référence absolue) est **incluse en phase 2** comme mécanisme principal (pas une question ouverte) | Revue §10 + spike validé : résout faux négatifs et `na` à nœud unique |
| **Provider etcd explicite** | Restriction documentée : seul le provider etcd est couvert en v1 (`config_provider: yaml` hors scope) | Revue §11 |
| **Healthcheck `not_measured`** | `/v1/healthcheck` sans trafic : état **`not_measured`** (distinct de `0/0` et `—`), avec les 3 états de #281. **Retiré post-v3.0** avec la supervision des backends (voir §3.6) | Revue §12 : instabilité par construction |
| **Sonde HTTPS** | Erreur TLS classée **`tls_error`** (distinct de `down`), ou recommandation HTTP pour la sonde | Revue §13 |
| **Garde réseau e2e** | `NODE_ALLOW_LOOPBACK=true` requis en e2e (Control API sur `127.0.0.1`), documenté | Revue §3 : casse le dev local sinon |
| **Naming** | `node_count` → **`nodes_active_count`** (moins ambigu) | Revue mineurs |
| **Pool de concurrence** | Le poller **ne prend pas** de slots `probe.Acquire` (séparé des tests utilisateurs #330) | Revue §3 |
| **Multi-réplicas** | Risque documenté : chaque réplica sonde tous les nœuds (charge × N sur les DPs) | Revue mineurs |

## Changements post-v3.0 (amendements d'implémentation)

| Sujet | Changement | Date |
| --- | --- | --- |
| **Retrait de la supervision des backends** | La santé des upstreams **par nœud** (colonne « Backends », états `measured\|not_measured\|not_configured`, lecture de `/v1/healthcheck` dans le cycle de poll) est **supprimée** : le poller n'appelle plus `/v1/healthcheck` pour les backends, le champ `Health` a disparu du `NodeStatusCache` (`backends_state/healthy/total` inclus), et les colonnes/sections « Backends » ont été retirées des vues (Overview, onglet Nodes, drawer). Les autres supervisions restent intactes : State, Gateway, Config, Plugins, Cluster Health. La santé des upstreams reste supervisée **ailleurs** : page Upstreams (#281, Control API de l'**instance**) et test de route réel par nœud (phase 4). Voir §3.6, §3.8, §5.6, §6 | 2026-10-16 |
| **Affichage public du type d'instance** | Colonne « Instance type » dans l'Overview et la liste des instances : `standard` s'affiche **« Standard »**, `decoupled` s'affiche **« Multi-Node »** (libellé public ; l'option du formulaire devient « Multi-node (Decoupled) »). Sémantique §3.7 inchangée — affichage seulement | 2026-10-15 |
| **Lecture du cluster par instance** | Nouvel endpoint **`GET /instances/:id/cluster`**, ouvert à **tout rôle sur l'instance** : `cluster_health`, `cluster_reason`, compteurs et, par nœud, les états seulement — **jamais d'adresse ni de `last_error`**. La lecture « via l'Overview » ne suffisait pas : le contenu de `/overview` est le même pour tous les utilisateurs (#330), il montrait donc les nœuds de toutes les instances à tous. Voir §5.2, §5.3, §6.9 | 2026-12-02 |
| **Test de route sur un nœud** | La cible `node` est ouverte à **quiconque peut tester la route** (`mayWriteRoutes`), pour que les développeurs diagnostiquent une propagation. `all_nodes` reste réservé à `super_admin`. Voir §5.3, §7 | 2026-12-02 |
| **`cluster_reason`** | Code de la raison d'un cluster `critical` ou `degraded` : `no_traffic`, `node_down`, `drift`. Émis par `/instances/health`, l'Overview et `/cluster`. Voir §3.4, §5.6 | 2026-12-02 |
| **Cache d'un nœud désactivé** | Le dernier statut connu est **conservé** (affiché en grisé) au lieu d'être purgé ; `last_check_at` n'est pas mis à jour, pour qu'un vieil état ne paraisse pas récent. Voir §3.1 | 2026-12-02 |
| **Nœud créé désactivé** | `disabled_at` est posé **dès la création** quand `enabled=false`, sinon le rappel ne se déclencherait jamais. Voir §3.1, §4 | 2026-12-02 |
| **CGNAT paramétrable pour les nœuds** | `100.64.0.0/10` est **autorisé** par défaut : des DPs y vivent (réseau de pods EKS, Tailscale). **`NODE_BLOCK_CGNAT=true`** le bloque, `false` l'autorise. La garde du « Test connection » des upstreams, plus stricte, continue de le refuser. Voir §5.4.5, §9 | 2026-12-02 |
| **Affichage du cluster sur une ligne** | Overview : « État (x/y nodes · n disabled) », le nombre de nœuds entre parenthèses ; liste des instances : badge « État · x/y nodes · n disabled », précédé d'un badge rouge « Admin API unreachable » quand l'Admin API ne répond pas (amendé 2026-12-15, `spec-clusters.md` §3.1). Voir §6.2, §6.9 | 2026-12-02 |
| **Pas de lien « Manage nodes » dans l'Overview** | Retiré : la gestion des nœuds passe par la liste des instances, qui garde le lien vers l'onglet Nodes. Voir §6.9 | 2026-12-02 |
| **`tls_error` affiché « ERROR »** | La valeur de l'API ne change pas ; l'interface l'affiche « ERROR » dans les cinq langues. Voir §3.3 | 2026-12-02 |
| **Aide du champ gateway URL** | Le formulaire Add / Edit Node explique à quoi sert `gateway_url` : surveiller le canal trafic et tester une route sur ce nœud. Voir §6.5 | 2026-12-02 |
| **Listes décodées en streaming, limite à 64 MiB** | Les listes de configuration sont décodées entrée par entrée (`json.Decoder`) : seuls `id` et `modifiedIndex` sont gardés, la mémoire suit le nombre de ressources et non la taille de la réponse (mesuré : 4 MiB au lieu de 115 MiB pour une liste de 42 MiB). `NODE_MAX_BODY_BYTES` n'est plus un budget mémoire mais un garde-fou contre une réponse sans fin, et passe de 8 MiB à 64 MiB pour que les grosses configurations ne tombent pas en `too_large`. Le schéma des plugins, lu en entier pour son empreinte, garde sa propre borne de 8 MiB. Voir §5.5, §9, §11 | 2026-12-02 |
| **Lecture stricte des `NODE_*`** | Une valeur illisible empêche le démarrage en nommant la variable (avant : `NODE_MAX_PER_INSTANCE=1O0` donnait 1, `NODE_ALLOW_LOOPBACK=on` donnait `false`, sans message). Voir §9 | 2026-12-02 |
| **Raison `gateway_tls_error` et action « Tester la propagation »** | `degraded_reason` gagne `gateway_tls_error` (la négociation TLS de la gateway a échoué). L'action « Tester la propagation » d'un nœud en `drift` ouvre la liste des routes avec le prochain test sur `all_nodes`, faute de savoir quelle route a dérivé. Voir §3.2, §7 | 2026-12-02 |
| **`control_api_url` non lu pour un CP, 422 sur un nœud sans gateway** | Une instance qui supervise des nœuds ne lit plus son `control_api_url` pour la santé des upstreams (le CP ne sert pas de trafic) ; la valeur reste enregistrée et le formulaire le dit. Un test de route visant un seul nœud sans `gateway_url` donne 422 `node_has_no_gateway` ; un nœud inconnu, 404 `node_not_found`. Les refus de nœud sont traduits dans le drawer de test. Voir §3.8, §5.6, §7 | 2026-12-02 |
| **Drift clé par clé, ids qui diffèrent, `orig_modifiedIndex`** | La comparaison par empreinte (qui pouvait confirmer un faux `drift` sous des écritures continues) est remplacée par la comparaison clé par clé de la spec v3.1 : seules les clés stables à la référence comptent, une clé en avance sur le nœud est ignorée. Le statut et le drawer listent les ids qui diffèrent ; « Tester la propagation » ouvre la première route en cause. Les révisions des routes viennent de `orig_modifiedIndex` quand il est présent. Voir §3.5, §4, §6.6, §7 | 2026-12-02 |
| **Page `/nodes`, carte « Cluster », libellé « Admin API », indice sur un 404** | Page `/nodes` pour tous les rôles et carte « Cluster » de l'Overview pour les rôles autres que super admin, toutes deux lues sur `/cluster` sans adresse ; le point d'état d'une instance qui a des nœuds est libellé « Admin API » ; un test qui répond 404 sur un nœud dont les routes ne sont pas `in_sync` dit que le changement ne l'a peut-être pas encore atteint. Voir §6.3, §6.8bis, §6.9, §7 | 2026-12-02 |
| **Champs non prévus** | `Node.tags` (liste libre, optionnelle) et `NODE_TEST_TIMEOUT_SEC` (timeout du test de connexion manuel, défaut 10 s). Voir §4, §9 | 2026-12-02 |
| **Ordre d'affichage stable** | Les instances et les nœuds sont renvoyés triés par `created_at` **décroissant** (le plus récent d'abord, dates inconnues en fin, id en départage) : l'ordre ne dépend plus de l'itération aléatoire des maps etcd Go | 2026-10-14 |


## 1. Contexte et problème

Le dashboard gère des « instances » définies comme **une Admin API + une clé**. En mode decoupled, seul le Control Plane (CP) expose une Admin API : l'opérateur enregistre le CP comme instance et gère la configuration à travers lui. Les Data Planes (DP) :

- n'ont **pas d'Admin API** : ils ne sont pas enregistrables comme instances (le test de connexion exige la forme d'une réponse Admin API, `services/instance.go:400`) ;
- ne s'enregistrent **nulle part** (ni dans etcd ni via l'Admin API) : l'auto-découverte est impossible en principe ;
- exposent une **Control API** (port 9090, `enable_control: true`) en lecture : `/v1/healthcheck`, `/v1/routes`, `/v1/services`, `/v1/upstreams`, `/v1/schema`.

**Conséquence** : un DP mort, désynchronisé ou dégradé est invisible. Le CP répond « connecté » alors que le trafic peut échouer sur une partie du cluster.

**Objectif** : permettre à l'opérateur de **déclarer** les DPs d'un cluster comme nœuds supervisés rattachés à l'instance-CP, avec une supervision **strictement en lecture seule**, puis (phase 4) de diagnostiquer une propagation en échec en testant une route nœud par nœud.

## 2. Objectifs et non-objectifs

### Objectifs

1. Modèle `Node` rattaché à une `Instance` (le CP), persisté dans etcd.
2. CRUD déclaratif et manuel, avec test de connexion à l'enregistrement.
3. Polling périodique en lecture seule : joignabilité de la Control API, sonde de trafic optionnelle sur la gateway, **synchronisation de config contre référence CP (Admin API)**, empreinte des plugins. *(La santé des backends a été retirée post-v3.0, voir §3.6.)*
4. États explicites (`unknown`, `healthy`, `degraded`, `unreachable`, `disabled`) et **état de cluster séparé** (`cluster_health`) qui alimente une vue agrégée.
5. Page Nodes (`super_admin` seul), états du cluster lisibles par tout rôle sur l'instance (`/cluster`, sans adresses), pastille à trois couleurs.
6. Traçabilité des désactivations : date enregistrée et **rappel calculé serveur** si un nœud reste désactivé trop longtemps.
7. Gestion des nœuds (fiches avec adresses, écriture) réservée à `super_admin`.
8. Phase 4 : test de route par nœud ou sur tous les nœuds.

### Non-objectifs

- Auto-découverte des DPs (impossible : les nœuds ne s'enregistrent nulle part).
- Toute écriture vers une Control API (`PUT /v1/plugins/reload`, `POST /v1/gc`, etc.) : API non authentifiée, le backend ne doit jamais devenir un relais d'écriture.
- Gestion de configuration sur un DP (la config n'appartient qu'au CP).
- Historique, métriques long terme, alerting externe (le rappel visuel de désactivation prolongée est interne à l'UI).
- Découverte via orchestrateur (K8s/Docker) : piste future.
- Couverture de la dérive pour les ressources absentes de la Control API (consumers, SSL, global rules, plugin configs) : limite de la v1, documentée.
- Provider `yaml` standalone (restriction : etcd uniquement).

## 3. Sémantique de référence

Cette section est la source de vérité pour le backend, l'UI et la documentation.

### 3.1 Nœud actif ou désactivé (`enabled`)

Un nœud `enabled=false` :

- n'est **pas sondé** (aucune requête sortante). Son dernier statut connu reste en cache et s'affiche en grisé ; son état passe à `disabled` et `last_check_at` n'est **pas** mis à jour (amendé 2026-12-02) ;
- n'est **pas compté** dans `nodes_active_count` ni dans les agrégats de santé ;
- est **exclu** de la comparaison de config, de l'empreinte plugins et des cibles de test (spécifique comme « all nodes ») : il faut le réactiver pour le cibler ;
- reste visible (grisé, état `disabled`), modifiable et supprimable.

**Traçabilité de la désactivation** :

- Le passage `enabled: true → false` horodate le nœud (`disabled_at`, voir 4). Le retour à `true` efface ce champ (`null`). Un nœud **créé** avec `enabled=false` est horodaté à sa création (amendé 2026-12-02).
- **Compteur dans l'indicateur de l'instance** : la liste des instances et l'en-tête affichent les nœuds désactivés à part, via `node_disabled_count` — par exemple « ● Connecté · 3/4 nœuds · 1 désactivé ». Un cluster entièrement sain mais avec des nœuds désactivés reste vert : la désactivation est un acte déclaré, pas une panne. **Ce champ est émis dès qu'il est > 0**, même si tous les nœuds sont désactivés (`nodes_active_count=0`).
- **Rappel visuel d'oubli** : au-delà de `NODE_DISABLED_REMINDER_DAYS` jours de désactivation (défaut 7), **le serveur renvoie `disabled_reminder: true`** pour ce nœud. Le frontend affiche alors une icône + texte « désactivé depuis X jours » (style avertissement) dans la table des nœuds et dans le compteur de l'instance. Ce rappel est **informatif** : il ne change ni l'état du nœud (`disabled`) ni celui du cluster, et ne génère aucune notification externe. Le calcul de la durée est fait côté serveur (pas de "fausse date" en test frontend).

Cas d'usage : maintenance planifiée sans passer l'instance en orange — mais un nœud « oublié » en maintenance doit ressortir visuellement. Si tous les nœuds sont désactivés, l'instance est traitée comme sans cluster actif (comportement existant) et l'UI affiche « 0 nœud actif ».

### 3.2 États d'un nœud

Chaque nœud a un **canal de contrôle** (Control API, toujours présent) et, si `gateway_url` est renseigné, un **canal de trafic** (port gateway).

| État | Condition |
| --- | --- |
| `unknown` | Aucun cycle terminé depuis le démarrage, la création ou un changement d'URL ; ou dernier check plus ancien que 3 × l'intervalle (cache périmé) |
| `healthy` | Tous les canaux configurés répondent |
| `degraded` | Exactement un des deux canaux configurés échoue. Raison exposée : `control_api_down`, `gateway_down` ou `gateway_tls_error` (amendé 2026-12-02), traduite dans l'infobulle du badge |
| `unreachable` | Tous les canaux configurés échouent (si seule la Control API est configurée : Control API KO) |
| `disabled` | `enabled=false` |

L'empreinte des plugins **n'influence pas** l'état du nœud : un upstream en échec est généralement un problème applicatif, pas un problème de DP. *(La supervision des backends, retirée post-v3.0, n'influait pas non plus — voir §3.6.)*

### 3.3 Ce que « reachable » signifie

- `control_api.reachable = true` : la Control API répond en 2xx. Cela **ne prouve pas** que le DP sert du trafic.
- `gateway.state = up` : le port gateway renvoie une réponse HTTP quelconque (y compris 404 d'APISIX pour route inconnue). Cela prouve que le listener tourne, pas que les routes fonctionnent. Échec de connexion, timeout : `down`. **Erreur TLS (handshake échoué) : `tls_error`** (distinct de `down`, cf. revue §13). L'API renvoie `tls_error` ; l'interface l'affiche **« ERROR »** (amendé 2026-12-02).
- Seul le test de route par nœud (phase 4) prouve qu'une route précise est servie.

Ces définitions sont reprises mot pour mot dans les tooltips de l'UI et dans `deploy/README.md`.

### 3.4 État du cluster et statut de l'instance (CORRIGÉ vs v2.1)

**Nouveau champ `cluster_health`** (séparé de `instance.status`) calculé sur les nœuds `enabled` :

| `cluster_health` | Condition |
| --- | --- |
| `absent` | Aucun nœud actif déclaré (instance traditionnelle ou tous désactivés) |
| `unknown` | Tous les nœuds actifs sont `unknown` |
| `critical` | Aucun nœud dont **le canal trafic est `up`**. Pour un nœud sans `gateway_url`, on retombe sur son état global (`healthy` compte). Définition durcie (revue §5) |
| `degraded` | Au moins un nœud `degraded` ou `unreachable`, ou au moins une dérive de config **confirmée** (`drift`, pas `drift_pending`) |
| `healthy` | Sinon |

**`cluster_reason`** (amendé 2026-12-02) : code de la raison, émis seulement pour `critical` et `degraded` :

| `cluster_reason` | Quand |
| --- | --- |
| `no_traffic` | `critical` : aucun nœud actif n'a son canal trafic `up` |
| `node_down` | `degraded` : au moins un nœud `degraded` ou `unreachable` (prioritaire sur `drift` quand les deux tiennent) |
| `drift` | `degraded` : tous les nœuds répondent, mais au moins un a une dérive confirmée |

**Statut de l'instance affiché** (`instance.status` reste l'enum existant `Connected|Disconnected|Unknown`, inchangé) :

| Situation | `instance.status` | `cluster_health` | Couleur affichée |
| --- | --- | --- | --- |
| Pas de cluster actif | Comportement existant | `absent` | — |
| CP injoignable | `Disconnected` | (les nœuds restent sondés) | rouge |
| CP ok, cluster unknown | `Connected` | `unknown` | vert + mention "vérification" |
| CP ok, cluster healthy | `Connected` | `healthy` | vert |
| CP ok, cluster degraded | `Connected` | `degraded` | **orange** |
| CP ok, cluster critical | `Connected` | `critical` | **rouge**, libellé distinct de Disconnected |

La couleur ne porte jamais seule l'information : chaque état a une icône et un texte (accessibilité). Le compteur de nœuds désactivés (3.1) est affiché indépendamment de cet état.

**Impact sur l'existant** : `instance.status` ne change pas (pas de nouveau variant), donc `healthReason` (#340) et les filtres existants ne cassent pas. C'est `cluster_health` qui porte les nouveaux états.


### 3.5 Synchronisation de config (`config.state`) — RÉFÉRENCE CP PRIORITAIRE

Le backend ne lit pas l'etcd du cluster (frontière de sécurité maintenue). La détection repose sur la **comparaison avec la référence CP** (Admin API) comme mécanisme principal, et sur la comparaison inter-nœuds comme vérification secondaire.

**Mécanisme principal (validé par le spike §11)** :

Le backend lit déjà l'Admin API du CP pour les autres fonctionnalités. Le `modifiedIndex` de l'Admin API et celui de la Control API d'un DP sont **identiques** pour une même ressource (même index etcd). La référence CP résout :

- le faux négatif « tous les nœuds en retard » (le CP n'a pas publié, etcd en panne) ;
- l'état `na` à nœud unique (un seul DP peut être comparé au CP).

**Comparaison clé par clé** (amendé 2026-12-02, spec v3.1 §3.7 ; remplace l'empreinte SHA-256 par type) : pour chaque type de ressource (`routes`, `services`, `upstreams`), le backend garde la liste `id → révision` de chaque nœud et celle de la référence, pour la synchronisation courante **et la précédente**. Jamais les corps de réponse.

- **Révision** : `modifiedIndex` ; pour une route, **`orig_modifiedIndex`** quand la Control API le donne (la révision de la route telle qu'écrite ; vérifié sur APISIX 3.16 avec `service_id` et `plugin_config_id` : les deux valeurs sont présentes et égales à celle de l'Admin API).
- **Clé stable** (*settled*) à la référence : présente avec la même révision aux deux dernières lectures, ou absente des deux. Avant la deuxième lecture, aucune clé n'est stable.
- Une clé **diffère** sur un nœud quand il ne l'a pas, l'a à une autre révision, ou l'a alors que la référence ne l'a pas.
- Une clé que le nœud a à une révision **supérieure** à celle de la référence (ou qu'il a seul, à une révision supérieure à tout ce que la référence a lu) a été écrite après la lecture de la référence : le nœud est **en avance**, ce n'est pas un écart. Exception : une ressource **supprimée** que le nœud a gardée est un écart. Est tenue pour supprimée celle que le CP listait et ne liste plus, et celle qu'un nœud avait à une synchronisation et que le CP ne liste pas à la suivante (modifiée puis supprimée entre deux lectures, ou supprimée avant le démarrage du backend). Elle reste tenue pour supprimée tant qu'un nœud ne répond pas ou est désactivé, car il peut l'avoir encore (amendé 2026-12-24).
- Chaque clé stable qui diffère a son propre compteur de synchronisations consécutives ; une clé qui cesse de différer, ou n'est plus stable, repart de zéro.

**États par type de ressource** (revue §6 : clarification demandée) :

Chaque nœud expose un état **par type** (`routes`, `services`, `upstreams`) :

| `config.state[type]` | Condition |
| --- | --- |
| `unknown` | Pas encore de cycle de sync réussi pour ce type |
| `in_sync` | Aucune clé ne diffère |
| `drift_pending` | Des clés diffèrent, mais aucune n'est stable, ou les stables diffèrent depuis moins de K synchronisations (propagation en cours, écritures continues) |
| `drift` | Au moins une clé **stable** diffère depuis K synchronisations consécutives (K = `NODE_DRIFT_CONFIRMATIONS`, 2 par défaut). Au plus tôt à la synchronisation K+1, puisque rien n'est stable à la première |
| `too_large` | Réponse au-delà de la limite (voir 5.5) : type exclu de la comparaison |
| `na` | Fetch échoué (nœud injoignable, timeout) pour ce type : aucune comparaison possible |

**Règle de cumul pour l'état global du nœud** (un seul `config.state` affiché dans la table) :

```
drift > drift_pending > too_large > unknown > na > in_sync
```

Le pire état parmi les trois types remonte. Exemple : `routes: in_sync`, `services: drift`, `upstreams: in_sync` → état global du nœud = `drift`. Pour chaque type qui diffère, le statut garde les **ids qui diffèrent** (20 au plus, ceux que la référence a encore en premier) et leur nombre total : le drawer les affiche (amendé 2026-12-02).

Une configuration écrite en continu ne donne donc au plus que `drift_pending` sur les clés qu'elle touche, jamais un faux `drift` (vérifié par test, et sur APISIX 3.16 avec une écriture avant chaque synchronisation).

**Comparaison inter-nœuds (vérification secondaire)** :

Si la référence CP échoue (CP injoignable, Admin API en erreur), le backend retombe sur la comparaison inter-nœuds : la référence est la liste que le plus grand groupe de nœuds a à l'identique ; en cas d'égalité, celle qui a la révision la plus haute. Il faut au moins deux nœuds qui répondent. La même comparaison clé par clé s'applique. Un nœud qui diffère reçoit un indice `behind` ou `ahead` selon sa révision la plus haute, présenté comme une heuristique.

**Seuls `drift` confirmés dégradent le cluster.** `drift_pending` est visible dans le drawer mais n'a aucun effet sur `cluster_health`. Les compteurs sont remis à zéro dès qu'une synchronisation trouve le nœud cohérent, ou que le nœud est créé, modifié ou réactivé.

**Limites documentées** (infobulle UI + README) :

- L'indicateur n'est jamais une preuve : il signale une divergence, pas sa cause.
- Seuls routes, services et upstreams sont couverts (consumers, SSL, global rules, plugin configs hors scope).
- Provider etcd uniquement (`config_provider: yaml` hors scope, revue §11).

**Contraintes de parsing validées par le spike (phase 0)** :

- Les réponses vides sont `{}` et non `[]` (`/v1/routes`, `/v1/services`, `/v1/upstreams`, `/v1/healthcheck`), et le healthcheck avant trafic porte `"nodes":{}` : le parser accepte les deux formes. *(Post-v3.0 : `/v1/healthcheck` n'est plus sondé par le poller pour les backends ; il reste utilisé par la santé des upstreams de l'instance — `upstream_health.go` — et la reachability du nœud.)*
- L'ordre des clés JSON n'est **pas déterministe entre nœuds** (mesuré) : il est interdit de comparer un corps brut — seuls les couples `id → révision` sont comparés.
- Propagation CP → DPs mesurée < 200 ms : K = 2 cycles à 60 s est très conservateur, inchangé.

### 3.6 Santé des plugins (la supervision des backends est retirée post-v3.0)

- **Backends — RETIRÉ post-v3.0** (décision produit du 2026-10-16) : la supervision de la santé des upstreams **par nœud** est supprimée. Concrètement :
  - le poller **n'appelle plus** `/v1/healthcheck` pour les backends (la fonction `probeHealth` et ses agrégateurs ont été supprimées) ;
  - le champ `Health` (`backends_state`, `backends_healthy`, `backends_total`) a été retiré du `NodeStatusCache` ;
  - les colonnes/sections « Backends » ont été retirées des vues (sous-tableau « Cluster nodes » de l'Overview, onglet Nodes, drawer) et des clés i18n.
  
  La santé des upstreams reste supervisée **ailleurs** : page **Upstreams** (#281, lecture directe de la Control API de l'**instance**, `upstream_health.go`) et **test de route réel par nœud** (phase 4, qui expose une divergence de propagation de bout en bout).

- **Plugins** : empreinte du JSON de `/v1/schema` **canonicalisé** (clés triées) avant hash, car l'ordre des clés n'est pas stable. État : `same`, `different` (avec groupes), `na` (nœud unique) ou `unknown`. Une divergence est un **avertissement informatif** (elle est normale pendant une montée de version progressive) et **ne dégrade pas le cluster** (pas d'impact sur `cluster_health`).

### 3.7 Type d'instance : `standard` ou `decoupled` (déclaratif)

Le dashboard ne peut pas détecter l'architecture d'une gateway (analyse confirmée : l'Admin API est identique dans les deux cas). Le type est donc **déclaré par l'opérateur** à l'enregistrement :

- **Nouveau champ `type` sur l'Instance** : `standard` (défaut) | `decoupled`. Rétrocompatibilité : une instance existante sans champ vaut `standard`. *(Post-v3.0 : l'UI l'affiche avec un libellé public — colonne « Instance type » `Standard` / `Multi-Node` ; option du formulaire « Multi-node (Decoupled) ». Sémantique inchangée, affichage seulement. Depuis le 2026-12-08 : « Standard », « Standard cluster » et « Decoupled cluster », voir la [spec des clusters](spec-clusters.md).)*
- **Formulaire Add/Edit Instance** : sélecteur « Deployment type : Standard / Decoupled ». En `decoupled`, l'aide contextuelle précise que `admin_api_url` doit pointer sur le **Control Plane** du cluster.
- **Liste des instances** : seul le CP apparaît (c'est une instance comme les autres), avec un badge « decoupled ». **Les DPs n'apparaissent jamais dans cette liste** — ils ne sont pas des instances.
- **Onglet Nodes** : ouvert à **toute instance**, **uniquement pour `super_admin`** (amendé 2026-12-07, spec v3.1 changement 7). Sur une instance `standard`, les nœuds sont les serveurs d'un **cluster standard** (voir ci-dessous). Le refus `nodes_require_decoupled` n'existe plus. Le type ne change rien au proxy ni à l'ownership.
- **Cluster standard** (ajouté 2026-12-07 ; **remplacé le 2026-12-08 par la [spec des clusters](spec-clusters.md)** : le type est déclaré dès le premier nœud, un serveur peut avoir sa propre Admin API, et le dashboard bascule de l'une à l'autre) : plusieurs APISIX complets (mode *traditional*, chacun avec son Admin API et son trafic) sur **le même cluster etcd et le même préfixe**, donc avec la même configuration. Ce n'est pas un nouveau type : c'est une instance `standard` qui a des nœuds, affichée « Standard cluster » **à partir de 2 nœuds déclarés** (désactivés compris) ; en dessous, elle reste « Standard » et sa page de nœuds dit qu'il s'agit d'un serveur seul (amendé 2026-12-08). Règles : (1) on enregistre **un** serveur comme instance et on déclare **tous** les serveurs comme nœuds, le serveur enregistré compris ; (2) les autres serveurs ne sont pas enregistrés comme instances ; (3) l'Admin API du serveur enregistré est la référence de synchronisation, sans bascule automatique vers un autre ; (4) le `control_api_url` de l'instance reste lu pour la santé des upstreams. Les `config.yaml` (plugins activés, clés de chiffrement) restent à la charge de l'opérateur.
- **Overview** : les nœuds supervisés sont affichés **regroupés sous leur CP** (ligne CP + sous-lignes nœuds, ou colonne « Cluster Nodes » détaillée), visibles par le `super_admin` ; tout autre rôle voit les états des nœuds de **son instance courante** via `/cluster` (amendé 2026-12-02, §5.3). Une instance `standard` sans nœud n'a pas de groupe de nœuds.

### 3.8 Champs Instance existants et leur rôle en mode decoupled (NOUVEAU §, revue §1)

L'Instance possède déjà deux champs d'URL utilisés par le dashboard :

| Champ | Rôle en mode `standard` | Rôle en mode `decoupled` |
| --- | --- | --- |
| `admin_api_url` | Pointe l'Admin API de la gateway | Pointe l'Admin API du **CP** |
| `control_api_url` | Pointe la Control API pour lire la santé des upstreams (#281) | **Non lu** (amendé 2026-12-02, spec v3.1) : le CP ne sert pas de trafic et n'a pas de checker utile. La valeur reste enregistrée et s'applique de nouveau si l'instance repasse en `standard` ; le formulaire le dit |
| `gateway_url` | URL de test de route, pointe la gateway | Pointe un **load balancer** devant les DPs, ou un DP représentatif (jamais le CP, qui ne sert pas de trafic). Utilisé par le test de route « Instance gateway » (phase 4) |

**Conséquence pour la santé des upstreams** (#281) — **corrigé post-v3.0** :

La santé des upstreams est lue **directement sur la Control API de l'instance** (`instance.control_api_url`, `handlers/upstream_health.go`, cache local de 3 s) pour une instance `standard`. Pour une instance qui supervise des nœuds (`decoupled`), elle **n'est pas lue** (amendé 2026-12-02, spec v3.1) : le CP ne sert pas de trafic, et le badge serait vide ou trompeur ; la page Upstreams n'affiche donc pas de santé pour cette instance, sans avertissement. L'agrégation depuis les DPs n'est pas implémentée (retrait des backends maintenu) : la lecture de bout en bout passe par le **test de route par nœud** (phase 4).

## 4. Modèle de données

### Champ `type` sur l'Instance existante

| Champ | Type | Règles |
| --- | --- | --- |
| `type` | string | `standard` (défaut si absent) \| `decoupled`. Déclaratif, jamais détecté. Modifiable via l'édition d'instance ; passer `decoupled → standard` est refusé (409 `instance_has_nodes`) tant que des nœuds sont rattachés |

### etcd, nouvelle branche sous `/apisix-dashboard/`

`/nodes/<instanceID>/<nodeID>`

| Champ | Type | Règles |
| --- | --- | --- |
| `id` | string | UUID généré par le backend |
| `instance_id` | string | Instance parente |
| `name` | string | Requis, **unique par instance** (409 `duplicate_node_name`) |
| `description` | string | Optionnel |
| `control_api_url` | string | Requis, http/https, **unique par instance après normalisation** (409 `duplicate_node_url`) |
| `gateway_url` | string | Optionnel, http/https. Active le canal de trafic et, en phase 4, le test de route |
| `enabled` | bool | Défaut `true`, sémantique en 3.1 |
| `tags` | string[] | Optionnel, libre, sans effet sur la supervision (amendé 2026-12-02) |
| `disabled_at` | timestamp \| null | Posé au passage `true → false` **ou à la création si `enabled=false`**, effacé (`null`) au retour à `true`. Non modifiable par l'API (champ géré par le backend). **Écrit dans la même transaction etcd que l'unicité** (revue mineurs : évite race condition) |
| `created_at`, `updated_at` | timestamp |  |

Contraintes :

- **Nombre maximal de nœuds par instance paramétrable** : `NODE_MAX_PER_INSTANCE` dans la configuration backend (défaut **50**, voir 9). Le dépassement renvoie 409 `node_limit_reached` en indiquant la limite courante. Ce n'est **pas** une constante en dur dans le code : la valeur est lue depuis la config (`internal/config`, env-driven comme le reste du backend), injectable par variable d'environnement ou fichier `.env` côté `deploy/`.
- URL sans identifiants (`user:pass@` rejeté).
- Unicité garantie sous concurrence par une transaction etcd (clé d'index secondaire) ou un verrou applicatif par instance, choix laissé à l'implémentation mais testé en concurrence.

### Statut (non persisté, cache mémoire)

Pattern identique à `upstreamHealthCache` / `instance_cache.go`. Par nœud :

- `state`, `degraded_reason`, `last_check_at`, `last_error` (restreint, voir 5.3) ;
- `control_api` : `reachable`, `latency_ms` ;
- `gateway` : `state` (`up`, `down`, `tls_error`, `not_configured`, `unknown`), `http_status`, `latency_ms` ;
- `config` : état **par type** (`routes_state`, `services_state`, `upstreams_state`), `state` global (cumul), `drift_types`, `drift_cycles` (compteur le plus haut), index maximum par type, indice `behind`/`ahead`, et **`diff`** : par type, les ids qui diffèrent (20 au plus) et leur nombre (amendé 2026-12-02) ;
- ~~`health` : `backends_state`, `backends_healthy`, `backends_total`~~ — **retiré post-v3.0** avec la supervision des backends (voir §3.6) ;
- `plugins` : `state`, `schema_fingerprint` ;
- **`disabled_reminder`** : booléen calculé serveur (>= `NODE_DISABLED_REMINDER_DAYS`).

Avec plusieurs réplicas du backend, chacun maintient son propre cache : acceptable en v1, l'état affiché peut différer brièvement d'un réplica à l'autre.

### Choix de design : pas de concept « Cluster »

Un cluster = une Instance + ses Nodes : une instance `decoupled` (le CP et ses DPs) ou une instance `standard` (cluster standard, §3.7, amendé 2026-12-07). Ownership et switcher sont inchangés.


## 5. Backend (`api/`)

### 5.1 Fichiers

- `internal/models/models.go` : type `Node`, ajout `cluster_health` sur `InstanceHealth`
- `internal/services/node.go` : CRUD, persistance etcd, unicité, gestion de `disabled_at` en transaction, limite `NODE_MAX_PER_INSTANCE`
- `internal/services/node_poll.go` : poller, cache de statut, calcul d'états, **référence CP**, agrégation `cluster_health`
- `internal/services/node_guard.go` : client HTTP sortant sécurisé (5.4), partagé par le poller et la phase 4
- `internal/handlers/node.go` : HTTP

### 5.2 Endpoints (préfixe JWT existant `/api/v1`)

- `GET /instances/:id/nodes` : liste + statut courant
- `POST /instances/:id/nodes` : création, avec test de connexion
- `GET /instances/:id/nodes/:nodeId` : détail + statut
- `PUT /instances/:id/nodes/:nodeId` : mise à jour ; re-test et reset du statut si une URL change ; gestion de `disabled_at` si `enabled` change
- `DELETE /instances/:id/nodes/:nodeId` : suppression, purge du cache
- `POST /instances/:id/nodes/:nodeId/test` : test de connexion manuel
- `GET /instances/:id/cluster` (amendé 2026-12-02) : **tout rôle sur l'instance**. `cluster_health`, `cluster_reason`, compteurs, et par nœud : `id`, nom, état et raison, canal trafic, `has_gateway` (le nœud a une adresse de trafic, sans la donner : c'est ce qui le rend ciblable par un test de route), état de config global et par type, types en dérive, plugins, `last_check_at`, `disabled_at`, `disabled_reminder`. **Aucune adresse, aucun `last_error`.** Lit le cache du poller : aucune sonde dans la requête

Tout `nodeId` est vérifié contre `:id` : un nœud d'une autre instance renvoie 404.

### 5.3 RBAC et visibilité (VERROUILLÉ vs v2.1, revue §2)

**Règle R1** : la **gestion** des nœuds (fiches avec adresses, création, modification, suppression, test de connexion) requiert **`super_admin` uniquement**. Les **états** se lisent par instance via `/cluster` (amendé 2026-12-02). Ce niveau est déjà celui requis pour modifier une instance (`handlers/instance.go:343` refuse tout autre rôle). Plus d'hypothèse `instance_admin+`, plus de question ouverte.

| Action | Rôle requis |
| --- | --- |
| **Gérer les nœuds** (lire les fiches avec adresses, créer, modifier, supprimer, tester la connexion) | **`super_admin` uniquement** |
| Lire les états du cluster et des nœuds d'une instance (`GET /instances/:id/cluster`) | **Tout rôle sur cette instance** (amendé 2026-12-02) |
| Voir les nœuds dans l'Overview (agrégat, pas de détail) | `super_admin` ; les autres rôles passent par `/cluster` pour leur instance courante, car `/overview` est commun à tous les utilisateurs (#330) |
| Test de route sur **un nœud** (phase 4) | Quiconque peut tester la route (`mayWriteRoutes`) (amendé 2026-12-02) |
| Test de route sur **`all_nodes`** (phase 4) | `super_admin` |

**Visibilité des champs** : les URLs internes (`control_api_url`, `gateway_url`) et `last_error` révèlent la topologie réseau. Ils sont renvoyés aux `super_admin` uniquement. **`/cluster`** est routé derrière le middleware `rbac`, qui vérifie le rôle sur l'instance de l'en-tête `X-Instance-ID` : pour tout autre rôle que `super_admin`, l'`:id` du chemin doit être égal à cet en-tête, sinon 400 (sans quoi un viewer d'une instance lirait n'importe quelle autre). L'Overview (tous rôles) affiche l'agrégat sans URLs.

**Conséquence UI** (revue §2) :

- `/instances` fait partie de `SUPER_ADMIN_ONLY` (`src/hooks/usePermission.ts:40`). Un viewer ne verra jamais l'onglet Nodes.
- Les états des nœuds sont lisibles par tout rôle sur l'instance via **`/cluster`** (compteurs, pastilles), sans URLs ni détails techniques. L'Overview ne les porte que pour le `super_admin`, car son contenu est commun à tous les utilisateurs (amendé 2026-12-02).

### 5.4 Sécurité réseau (règles non négociables)

La Control API est **non authentifiée et pas read-only**. Toutes les requêtes sortantes passent par `node_guard.go` :

1. L'URL provient **uniquement de la fiche stockée**, jamais d'un paramètre, header ou corps de requête.
2. Schéma `http`/`https` uniquement ; hôte parsé ; **chemins fixes reconstruits** (`/v1/healthcheck`, `/v1/routes`, `/v1/services`, `/v1/upstreams`, `/v1/schema`) ; query et fragment supprimés ; identifiants dans l'URL rejetés.
3. **GET uniquement** vers une Control API. Aucun code ne peut émettre POST/PUT/DELETE vers elle.
4. **Redirections non suivies** (`CheckRedirect` renvoie `ErrUseLastResponse`) ; variables de proxy d'environnement ignorées.
5. **Dialer contrôlé** : l'adresse IP réellement connectée est vérifiée au moment du `connect` (`net.Dialer.Control`), ce qui neutralise le DNS rebinding. Plages **bloquées par défaut** : link-local `169.254.0.0/16` (métadonnées cloud) et `fe80::/10`, `fd00:ec2::254`, adresse non spécifiée `0.0.0.0/8`, multicast. **Le loopback est refusé sauf `NODE_ALLOW_LOOPBACK=true`** (revue §3 : requis en e2e et dev local, où la Control API est sur `127.0.0.1`). Les plages privées RFC 1918, `fc00::/7` et le **CGNAT `100.64.0.0/10`** restent **autorisées** (les DPs y vivent : le CGNAT sert de réseau de pods à certains clusters Kubernetes, comme EKS en custom networking, et à des réseaux superposés comme Tailscale). Le CGNAT se **bloque ou s'autorise** avec **`NODE_BLOCK_CGNAT`** (`false` par défaut : autorisé ; `true` : refusé, y compris déguisé en IPv6). D'autres plages se refusent en plus via `NODE_BLOCKED_CIDRS` (amendé 2026-12-02).
6. Timeout court dédié (3 s) ; réponse bornée (voir 5.5).
7. La même garde s'applique à `gateway_url` (sonde de trafic et phase 4).
8. HTTPS : certificats vérifiés avec les CA système. Pas d'option `skip verify` en v1 (question ouverte reste ouverte pour une extension future). **Erreur TLS (handshake échoué) classée `tls_error`** (distinct de `down`, revue §13) avec `last_error` explicite.

Les mêmes validations s'exécutent à l'écriture (retour 400 explicite) **et** à chaque connexion.

**Tests dédiés** (revue §3) : `169.254.169.254` refusé, hostname résolvant vers une IP bloquée (DNS rebinding), redirection non suivie, identifiants dans l'URL rejetés, aucune méthode non-GET vers une Control API.

### 5.5 Poller

- Une goroutine par backend (pas par requête) ; ne traite que les instances ayant des nœuds actifs. Démarrage immédiat avec jitter ; les statuts restent `unknown` jusqu'à la fin du premier cycle. Création ou changement d'URL d'un nœud : cycle immédiat pour ce nœud.
- **Trois cadences distinctes** : joignabilité + health (`NODE_POLL_INTERVAL`, 30 s), sync de config (`NODE_SYNC_INTERVAL`, 60 s), empreinte plugins (`NODE_SCHEMA_INTERVAL`, 5 min).
- **Concurrence bornée** (`NODE_POLL_CONCURRENCY`, défaut 10) pour éviter une rafale sur les gros clusters. **Le poller ne prend pas de slots dans `probe.Guard`** (revue §3) : les sondes de nœuds et les tests utilisateurs (#330) sont découplés.
- **Sonde de trafic** : un `GET` sur la racine de `gateway_url`, en 3 s ; toute réponse HTTP vaut `up` (y compris 404). Timeout ou échec de connexion : `down`. **Erreur TLS : `tls_error`** (revue §13).
- **Limites de réponse** (amendé 2026-12-02) : `NODE_MAX_BODY_BYTES` (défaut **64 MiB**) borne chaque liste. Une longueur annoncée (`Content-Length`) au-delà de la limite donne `too_large` sans rien lire ; une réponse envoyée par morceaux est comptée pendant la lecture et donne `too_large` dès qu'elle dépasse la limite (jamais une erreur de parsing). `last_error` l'indique. Le schéma des plugins (`/v1/schema`), lu en entier pour son empreinte, est borné à `min(NODE_MAX_BODY_BYTES, 8 MiB)`.
- **Stabilité par worker** : chaque worker APISIX synchronise etcd indépendamment et la requête tombe sur un worker arbitraire, d'où des écarts possibles de quelques instants. Parades : confirmation sur K synchronisations des seules clés stables, comparaison des couples `id → révision` indépendante de l'ordre de réponse, et si le spike montre une instabilité résiduelle, **échantillonnage de 3 requêtes par cycle** avec décision à la majorité. Le spike (phase 0) a confirmé la stabilité sur 2 workers → échantillonnage non nécessaire en v1, option conservée au cas où.
- **Référence CP** (revue §10, mécanisme principal) : pour chaque type de ressource (`routes`, `services`, `upstreams`), le poller lit l'Admin API du CP (`GET /apisix/admin/{type}`) une fois par synchronisation pour tous les nœuds de l'instance, et **avant** eux, puis compare chaque nœud à cette liste clé par clé (§3.5). Si le fetch CP échoue (CP injoignable, Admin API en erreur), retour à la comparaison inter-nœuds (groupe de référence). **Borne de taille** : si la liste Admin API dépasse `NODE_MAX_BODY_BYTES`, le type passe en `too_large` pour tous les nœuds (impossible de calculer la référence) et `last_error` l'indique. Cela résout le problème #288 (liste non paginée).
- **Décodage en streaming** (amendé 2026-12-02) : chaque liste (nœud ou CP) est décodée entrée par entrée avec `json.Decoder` ; seuls `id` (`value.id`, à défaut `id`) et `modifiedIndex` de chaque entrée sont gardés, le reste est lu sans être conservé. La mémoire d'une liste est donc celle de ses couples plus une entrée, quelle que soit sa taille : mesuré sur une liste de 42 MiB (40 000 routes), 4 MiB au plus contre 115 MiB pour une lecture complète suivie d'un parsing. Au pire, `NODE_POLL_CONCURRENCY` listes de nœuds sont lues en même temps, plus la liste du CP de chaque instance en cours de synchronisation. Les corps ne sont jamais conservés.
- **Dégradation gracieuse** : un nœud en échec n'entraîne jamais d'erreur sur la liste entière ; `last_error` est renseigné.
- Le poller continue de sonder les nœuds quand le CP est injoignable (les canaux contrôle/trafic des nœuds sont testés indépendamment).

### 5.6 Impact sur l'existant

- `InstanceResponse` et `InstanceHealth` : ajout de **`nodes_active_count`** (renommé, revue mineurs), `node_disabled_count`, `nodes_healthy`, `nodes_degraded`, `nodes_unreachable`, `nodes_unknown` et **`cluster_health`** (nouveau champ séparé), accompagné de **`cluster_reason`** (amendé 2026-12-02, §3.4). Le calcul est fait en un seul endroit (`services.SummarizeCluster`), partagé par `/instances/health`, l'Overview et `/cluster`. Ces champs sont **toujours émis** si l'instance est `decoupled`, même si `nodes_active_count=0` (revue §7). `node_disabled_count` est émis dès qu'il est > 0. Ils sont lus depuis le cache du poller : **aucune sonde synchrone** dans `GET /instances/health`, donc aucune surcharge du refresh de 30 s de l'overview.
- **`instance.status` reste l'enum existant** `Connected|Disconnected|Unknown` (inchangé, revue §4). C'est `cluster_health` qui porte `healthy|degraded|critical|unknown|absent`. Pas de casse des filtres, de `healthReason` (#340) ni des consommateurs existants.
- **Santé des upstreams** (#281, revue §1) — **corrigé post-v3.0, amendé 2026-12-02** : **lecture directe** de la Control API de l'instance (`instance.control_api_url`, `handlers/upstream_health.go`, cache local de 3 s) pour une instance `standard` ; **non lue** pour une instance qui supervise des nœuds (`Instance.SupervisesNodes`), dont le CP ne sert pas de trafic. Pas d'agrégation depuis les DPs (retrait des backends maintenu).
- Suppression d'une instance : cascade sur `/nodes/<instanceID>/*` et purge du cache.
- `models.HasResourcePermission` inchangé : les routes `/nodes/*` sont des routes `/api/v1` classiques (mais RBAC durci à `super_admin`).
- `internal/config` : ajout des variables de la section 9 (pattern env-driven existant).

## 6. Frontend (`src/`)

Fichiers : `src/apis/nodes.ts`, `src/routes/instances/nodes/...` (ou onglet), `src/components/NodeStatusBadge.tsx`.

1. **Formulaire Add/Edit Instance** : sélecteur **« Deployment type : Standard / Decoupled »** (défaut Standard). En `decoupled`, aide contextuelle : l'Admin URL doit être celle du **Control Plane**. Le passage `decoupled → standard` est bloqué tant que des nœuds existent (message d'erreur explicite).

2. **Liste des instances** : badge « decoupled » sur les instances de ce type ; colonne Connectivité enrichie, sur **une seule ligne** : un badge de la couleur de `cluster_health` portant l'état, puis les nœuds sains sur les nœuds actifs, par exemple « Healthy · 2/3 nodes », « Degraded · 1/3 nodes » (amendé 2026-12-02). **Si `node_disabled_count > 0`, mention séparée : « · 1 désactivé »** (style neutre, ou avertissement si `disabled_reminder=true` pour au moins un nœud). Les DPs n'apparaissent jamais comme lignes d'instances.

3. **Pastille d'en-tête** : vert (`healthy`), orange (`degraded`), rouge (`critical`), chacune avec icône et libellé. `cluster_health=absent` ou `unknown` : pas de pastille spéciale. **Quand l'instance a des nœuds, le point `Status` est libellé « Admin API »** dans son infobulle, pour le distinguer de la pastille du cluster ; la colonne Statut de l'Overview porte la même mention (amendé 2026-12-02, spec v3.1).

4. **Onglet Nodes** (`SUPER_ADMIN_ONLY`, revue §2) : visible uniquement sur les instances `decoupled` et uniquement pour `super_admin`. Table : Nom, Control API, Gateway, État, Config, Plugins, Actions. *(Post-v3.0 : la colonne Backends a été retirée, voir §3.6.)*
   - État : ✓ healthy, ⚠ degraded (raison), ✖ unreachable, … unknown, ⏸ disabled.
   - Config : affiche l'**état global cumulé** (règle de cumul §3.5) : ✓ in sync, ⏳ drift\_pending, ⚠ drift, `too_large`, — n/a, … unknown. Le drawer détaille les trois types.
   - Plugins : ✓ identiques, ⚠ différents.
   - **Nœud désactivé : ligne grisée avec « désactivé le \<date\> » ; si `disabled_reminder=true`, rappel visuel d'avertissement « désactivé depuis X jours » (icône + texte, jamais la couleur seule). Le calcul est fait serveur (revue §8).**

5. **Add / Edit Node** : name, description, `control_api_url` (requis), `gateway_url` (optionnel), toggle `enabled`. Le champ `gateway_url` porte une aide qui explique son utilité : c'est l'adresse où la gateway **de ce nœud** sert le trafic (pas sa Control API) ; elle permet de surveiller le canal trafic et de tester une route sur ce nœud ; sans elle, le canal trafic n'est pas surveillé (amendé 2026-12-02). Test de connexion au save, avec warning en cas d'échec comme pour les instances. Le toggle affiche la conséquence (« ne sera plus supervisé ») et, à la réactivation, l'effacement de la date de désactivation est implicite.

6. **Drawer détail** : état **par type** (`routes_state`, `services_state`, `upstreams_state`) avec index maximum par type, **les ids qui diffèrent** (20 au plus, « +N autres » au-delà ; amendé 2026-12-02), types en dérive et indice `behind`/`ahead`, empreinte plugins, `last_check_at`, `last_error` (si autorisé), `disabled_at` et `disabled_reminder` le cas échéant. *(Post-v3.0 : la section Backends du drawer a été retirée, voir §3.6.)*

7. **Tooltips** : sens de « reachable » (3.3) et limites de `in_sync` (3.5).

8. **Permissions** : `usePermission()` ; **`super_admin` seul** voit l'onglet Nodes et peut gérer les nœuds. Tout rôle sur une instance voit les états de ses nœuds via `/cluster` (amendé 2026-12-02).

8bis. **Page `/nodes`** (amendé 2026-12-02, spec v3.1) : ouverte à **tous les rôles**, dans la navigation de chacun (y compris `developer`). Elle montre l'instance courante depuis `/instances/:id/cluster` : la ligne du cluster (état, nœuds sains sur actifs, désactivés, raison) et une ligne par nœud (état, gateway, config, plugins), **sans aucune adresse**. Sans nœud : « Aucun nœud » pour un cluster ; une instance standard s'affiche elle-même, avec son nom et sa connexion. Pour un cluster, le seul `super_admin` a un lien « Manage nodes » vers les nœuds de ce cluster ; une instance standard n'en a pas (amendé 2026-12-08).

9. **Overview** : vue de **supervision**. Les autres rôles y ont une **carte « Cluster »** pour leur instance courante (lue sur `/cluster`, absente si l'instance n'a pas de nœud). Pour le `super_admin`, pour chaque instance `decoupled`, le CP est affiché avec ses nœuds **regroupés sous lui** (ligne CP expandable). La colonne cluster tient sur **une seule ligne** : l'état, puis le nombre de nœuds **entre parenthèses**, par exemple « Healthy (2/2 nodes · 1 disabled) ». L'Overview n'a **pas de lien** vers l'onglet Nodes : la gestion des nœuds passe par la liste des instances (amendé 2026-12-02). Une instance `standard` sans nœud reste une ligne simple ; avec des nœuds, elle se déplie comme un CP (amendé 2026-12-07). Les nœuds ne sont jamais présentés comme des instances autonomes.

### i18n (contrainte stricte du repo)

Clés `en` + `de`, `es`, `tr`, `zh` dans le même changement (`locale-keys.test.ts`). Aucun littéral en dur (`i18next/no-literal-string`, `local/no-prose-literal`). Clés écrites en dur au call-site (`t('nodes.status.degraded')`), pas de clé dynamique non déclarée. Les durées du rappel (« désactivé depuis X jours ») passent par l'interpolation i18n avec pluriels par langue.


## 7. Test de route par nœud (phase 4)

**But** : diagnostiquer une propagation en échec. Une route peut répondre 200 sur deux nœuds et 404 sur un troisième.

**Contrat** : extension du `POST /api/v1/test-route` existant avec un champ optionnel `target` :

- `target` absent : comportement et forme de réponse **strictement inchangés** (compatibilité) ;
- `target.type = instance` : instance gateway (`instance.gateway_url`), nouvelle forme ;
- `target.type = node` avec `node_id` : un nœud spécifique (`node.gateway_url`) ;
- `target.type = all_nodes` : tous les nœuds actifs ayant un `gateway_url`.

Quand `target` est présent, la réponse est **toujours** un objet `{ results: [...] }` contenant un tableau, même pour un seul nœud : plus de forme polymorphe. Chaque entrée contient `target` (`instance` ou `node`), `node_id`, `node_name`, `status`, `latency_ms`, `headers`, `body` (borné et indiqué comme tronqué si besoin), `error` et `skipped_reason`. Un nœud en timeout ou erreur réseau donne une entrée avec `error` renseigné et ne fait pas échouer les autres.

**Règles** :

1. Le `node_id` doit appartenir à l'instance de la route testée (sinon **404 `node_not_found`**) et être `enabled` (sinon **409 `node_disabled`**, revue §9 : le nœud existe). Un nœud sans `gateway_url` visé seul donne **422 `node_has_no_gateway`** (amendé 2026-12-02, spec v3.1) ; en `all_nodes`, il reste listé en `skipped_reason: no_gateway_url` (règle 5).
2. RBAC (amendé 2026-12-02) : `instance` et `node` sont ouverts à quiconque peut tester la route (`mayWriteRoutes`) ; **`all_nodes` est réservé à `super_admin`** (403 pour les autres rôles).
3. `all_nodes` n'accepte que `GET`, `HEAD` et `OPTIONS` ; sinon 400 `unsafe_method_for_all_nodes` (un POST ou DELETE serait exécuté N fois). Un nœud unique accepte les méthodes du test actuel.
4. L'URL de base provient du `gateway_url` stocké et passe par `node_guard.go` ; la construction de la requête (Host, headers, corps) réutilise celle de `route_test_handler.go`, seule l'URL de base change.
5. Fan-out parallèle à concurrence bornée, timeout par nœud, corps limité. Les nœuds sans `gateway_url` apparaissent en `skipped_reason: no_gateway_url`.

**Indice de propagation** (amendé 2026-12-02, spec v3.1) : quand un test répond **404 sur un nœud** dont l'état `routes` n'est pas `in_sync`, le résultat dit que le changement ne l'a peut-être pas encore atteint (la route peut exister et être en route).

**UI** : le sélecteur n'apparaît que si l'instance a des nœuds actifs avec `gateway_url`. Options : Instance gateway (défaut, `instance.gateway_url`), Nœud précis, Tous les nœuds (test de propagation, méthodes sûres uniquement, **affiché au `super_admin` seulement**). Les nœuds proposés viennent de `/cluster` (nœuds actifs avec `has_gateway`), que tout rôle sur l'instance peut lire (amendé 2026-12-02). Si les statuts divergent entre nœuds, un bandeau « divergence détectée » est affiché. Depuis un nœud en `drift`, une action « Tester la propagation » ouvre **la première route qui diffère** (ou, si seuls un service ou un upstream diffèrent, la liste des routes) de l'instance du nœud, en basculant sur cette instance ; le prochain test de route ouvert sur cette instance démarre sur `all_nodes`, et le préréglage tombe à la fermeture de ce test (amendé 2026-12-02).

## 8. Tests

| Couche | Tests |
| --- | --- |
| Go (`api/`) | CRUD, type d'instance (défaut `standard`, refus `nodes` sur `standard`, refus `decoupled → standard` avec nœuds), validation d'URL, unicité sous concurrence, **limite `NODE_MAX_PER_INSTANCE` respectée et configurable**, **`disabled_at` posé/effacé aux transitions de `enabled` en transaction etcd**, cascade delete, test de connexion (réponse bornée, timeout) ; **garde réseau** : 169.254.169.254 refusé, hostname résolvant vers une IP bloquée (rebinding), redirection non suivie, identifiants dans l'URL rejetés, aucune méthode non-GET vers une Control API ; **poller** : `unknown` avant le premier cycle, **référence CP** (empreintes égales, drift détecté), retour à comparaison inter-nœuds si CP échoue, `drift_pending` puis `drift` après K cycles, retour à `in_sync`, `too_large`, `disabled` exclu (non sondé, non compté), cache périmé ; **états par type** cumulés correctement ; empreinte plugins stable quel que soit l'ordre des clés ; agrégation de `cluster_health` pilotée par tableau (dont `critical` durci : canal trafic) ; **RBAC** : `super_admin` seul, refus pour autres rôles ; **phase 4** : nœud d'une autre instance → 404, nœud désactivé → **409 `node_disabled`**, POST en `all_nodes` → 400, échec partiel, forme de réponse |
| Vitest | Client API, badge et états, formatage de la colonne cluster (dont « 1 désactivé »), **`disabled_reminder` calculé serveur (pas de fausse date frontend)**, couleurs avec icônes, cumul états config par type |
| Playwright | `nodes.spec.ts` : ajout, édition, suppression, activation/désactivation (ligne grisée, date affichée, rappel si >= seuil), pastilles (`cluster_health`), compteur de désactivés sur la liste des instances, gating `super_admin` (viewer ne voit pas l'onglet, voit l'Overview), sélecteur de test de route (phase 4) ; POM `e2e/pom/nodes.ts`, sélecteurs via `uiCell` |

**E2E** (revue mineurs) : la stack publie déjà une vraie Control API (`E2E_CONTROL_PORT`, `apisix2`). Tester healthy/unreachable sur ces vrais nœuds (avec `NODE_ALLOW_LOOPBACK=true`), et réserver le mock HTTP à drift et `too_large`. Un mock HTTP léger de Control API reste utile pour scénarios déterministes (dérive, réponse géante).

## 9. Configuration et documentation

| Variable | Défaut | Rôle |
| --- | --- | --- |
| `NODE_POLL_INTERVAL` | `30s` | Joignabilité, sonde de trafic, health |
| `NODE_SYNC_INTERVAL` | `60s` | Fetch des listes pour la dérive |
| `NODE_SCHEMA_INTERVAL` | `5m` | Empreinte plugins |
| `NODE_POLL_TIMEOUT` | `3s` | Timeout par requête |
| `NODE_TEST_TIMEOUT_SEC` | `10` | Timeout du test de connexion manuel d'un nœud (amendé 2026-12-02) |
| `NODE_POLL_CONCURRENCY` | `10` | Nœuds sondés en parallèle |
| `NODE_MAX_BODY_BYTES` | `64MiB` | Taille maximale d'une liste, garde-fou et non budget mémoire : les listes sont décodées en streaming (amendé 2026-12-02, défaut 8 MiB auparavant) |
| `NODE_DRIFT_CONFIRMATIONS` | `2` | Cycles avant `drift` |
| **`NODE_MAX_PER_INSTANCE`** | **`50`** | **Nombre maximal de nœuds par instance (paramétrable)** |
| **`NODE_DISABLED_REMINDER_DAYS`** | **`7`** | **Seuil du rappel visuel de désactivation prolongée (jours)** |
| **`NODE_ALLOW_LOOPBACK`** | **`false`** | **Autoriser 127.0.0.0/8 (requis en e2e/dev local, revue §3)** |
| **`NODE_BLOCK_CGNAT`** | **`false`** | **`true` refuse le CGNAT `100.64.0.0/10` aux nœuds ; `false` l'autorise. Une valeur illisible empêche le démarrage (amendé 2026-12-02)** |
| `NODE_BLOCKED_CIDRS` | vide | Plages refusées **en plus** de la politique fixe (§5.4.5), séparées par des virgules. Une entrée invalide empêche le démarrage (amendé 2026-12-02) |

Toutes ces variables sont lues par `internal/config` (pattern env-driven existant : variables d'environnement, injectées via `.env` côté `deploy/`), validées au démarrage (valeur > 0, durées parsables) — aucune constante en dur. **Lecture stricte** (amendé 2026-12-02) : un nombre qui n'est pas un entier complet, un booléen autre que `true`/`false`/`1`/`0`/`yes`/`no` ou une plage illisible empêche le démarrage en nommant la variable, au lieu de retomber sur la valeur par défaut ; une adresse seule dans `NODE_BLOCKED_CIDRS` vaut cette adresse.

À documenter dans `CLAUDE.md` et `deploy/README.md` : prérequis `enable_control: true`, exposition réseau **interne** de la Control API (jamais publique), avertissement sécurité, sens de « reachable », limites de `in_sync` (provider etcd uniquement), procédure de maintenance (désactiver un nœud, signification du rappel), mise à jour de l'architecture (modèle Node, keyspace, endpoints, nouvelles variables de config), **`NODE_ALLOW_LOOPBACK=true` requis en e2e et dev local**.

## 10. Phases

| Phase | Contenu | Effort |
| --- | --- | --- |
| **0 — Spike** | Sur un vrai DP (versions ciblées, plusieurs workers) : forme de `/v1/healthcheck`, stabilité des `modifiedIndex` entre workers et entre requêtes, taille des réponses `/v1/routes` et `/v1/schema`, comportement d'une réponse vide, **comparabilité Admin API / Control API (validé : modifiedIndex identiques)**. Résultats consignés et ajustement de 3.5, 3.6 et 5.5 | **✅ TERMINÉ** (rapport 2026-10-09) |
| **1 — Backend CRUD** | Modèle (dont `disabled_at` en transaction), service, handlers, garde réseau, **RBAC `super_admin`**, test de connexion, unicité, limite configurable, cascade, tests Go | \~3-4 j |
| **2 — Poller et statut** | `node_poll.go`, cache, états (dont états par type + cumul), **référence CP** (prioritaire), agrégation `cluster_health` (séparé), **agrégation santé upstreams depuis DPs**, **calcul `disabled_reminder` serveur**, intégration à `InstanceHealth`, tests | \~5-6 j (référence CP +1j) |
| **3 — Frontend** | Client API, onglet Nodes (`super_admin`), badges, pastille orange/rouge (`cluster_health`), compteur de désactivés, rappel de désactivation (booléen serveur), drawer (états par type), **Overview accessible tous rôles**, i18n 5 langues, vitest + e2e | \~4-5 j |
| **4 — Test de route par nœud** | Extension de `test-route`, fan-out, UI du drawer, tests, **409 pour nœud désactivé** | \~3-4 j |

**Total phases 1-3 : \~12-15 jours. Phase 4 : +3-4 jours.** Les phases 1 à 4 sont livrables indépendamment après la phase 0 (terminée).

## 11. Risques et mitigations

| Risque | Mitigation |
| --- | --- |
| Control API non exposée par l'exploitant | Test de connexion, doc de déploiement, état `unreachable` clair |
| Le backend devient un relais ou un vecteur SSRF | URL stockée seule, chemins fixes, GET only, dialer contrôlé, CIDR bloqués, redirections coupées, tests dédiés |
| Faux positifs de dérive (propagation, workers, écritures continues) | Comparaison clé par clé sur les clés stables à la référence, confirmation sur K synchronisations, clés en avance ignorées, `orig_modifiedIndex` pour les routes, référence CP (prioritaire), `drift_pending` sans effet (amendé 2026-12-02) |
| Faux négatifs (tous les nœuds en retard) | **Résolu par la référence CP** (Admin API, mécanisme principal) |
| Réponses volumineuses (`/v1/routes`) | Cadences séparées, décodage en streaming (mémoire indépendante de la taille), limite `NODE_MAX_BODY_BYTES` avec `too_large`, concurrence bornée (§5.5, amendé 2026-12-02) |
| Interprétation de « reachable » comme « sert du trafic » | Définitions en 3.3, tooltips, sonde de trafic optionnelle, test de route par nœud |
| Orange permanent dû à une dérive de plugins | Plugins informatifs uniquement, hors `cluster_health` |
| Nœud oublié en maintenance | `disabled_at` + rappel visuel calculé serveur au-delà du seuil configurable |
| Limite de nœuds codée en dur devenue restrictive | `NODE_MAX_PER_INSTANCE` paramétrable, 409 explicite avec la limite courante |
| Doublons de nœuds | Unicité nom et URL normalisée, transaction etcd, 409 |
| Registre obsolète en environnement dynamique (K8s, autoscaling) | Limite documentée de la v1, piste d'import automatisé hors scope |
| Loopback bloqué en dev local / e2e | `NODE_ALLOW_LOOPBACK=true` (revue §3), documenté |
| Charge × N en multi-réplicas | Risque documenté (revue mineurs), acceptable en v1 |

## 12. Critères d'acceptation

1. L'opérateur enregistre un CP en choisissant le type **Decoupled** dans le formulaire d'instance, puis ajoute 3 nœuds depuis l'onglet Nodes (les nœuds d'une instance `standard` forment un cluster standard, §3.7). **Seul `super_admin` voit l'onglet.**
1bis. La liste des instances n'affiche que le CP (badge « decoupled ») — jamais les DPs ; l'Overview affiche les nœuds groupés sous leur CP, pour le `super_admin`, et les autres rôles lisent les états de leur instance via `/cluster` (amendé 2026-12-02) ; une instance existante sans type se comporte en `standard`.
2. Avant le premier cycle, les nœuds sont `unknown` et `cluster_health=unknown` (pas de dégradation).
3. Un DP arrêté passe `unreachable` en un cycle maximum sans casser la liste ; `cluster_health` passe `degraded` (orange), puis `critical` si **aucun nœud n'a son canal trafic `up`** (définition durcie).
4. Avec `gateway_url` renseigné, un port gateway coupé et une Control API vivante donnent `degraded` avec la raison `gateway_down`. Une erreur TLS donne `tls_error`.
5. Un nœud désactivé n'est pas sondé, n'est pas compté, et n'abaisse pas `cluster_health` ; **sa date de désactivation est enregistrée en transaction etcd et affichée** ; **l'indicateur de l'instance affiche « 1 nœud désactivé »**.
6. **Un nœud désactivé depuis >= `NODE_DISABLED_REMINDER_DAYS` jours a `disabled_reminder=true` (calculé serveur), affiché dans la table et dans le compteur de l'instance.**
7. **Référence CP** : une route ajoutée au CP est comparée clé par clé aux listes des DPs. Un DP en retard passe `drift_pending` puis `drift` une fois la clé stable et en écart K synchronisations de suite, avec l'id de la route dans le drawer ; une configuration écrite toutes les quelques secondes ne montre jamais `drift`. Si le CP est injoignable, retour à la comparaison inter-nœuds (groupe de référence). (Amendé 2026-12-02.)
8. **États par type** : un nœud avec `routes: drift`, `services: in_sync`, `upstreams: in_sync` a un état global `drift` (règle de cumul). Le drawer détaille les trois types.
9. Une réponse au-delà de la limite donne `too_large`, jamais une erreur de parsing.
10. **La création du (N+1)ᵉ nœud au-delà de `NODE_MAX_PER_INSTANCE` renvoie 409 `node_limit_reached` ; la limite se règle par la configuration backend, sans changement de code.**
11. **RBAC** : seul `super_admin` peut gérer les nœuds et voir leurs adresses. Un viewer de l'instance lit `/cluster` (états, sans adresse ni `last_error`) et ne voit pas l'onglet Nodes ; un utilisateur sans rôle sur l'instance reçoit 403 ; un `:id` différent de `X-Instance-ID` reçoit 400.
12. Aucune requête non-GET ne part vers une Control API ; les adresses de métadonnées cloud et le DNS rebinding sont bloqués (tests). **`NODE_ALLOW_LOOPBACK=true` permet 127.0.0.1 en e2e.**
13. Phase 4 : un développeur teste une route sur un nœud ; un `all_nodes` renvoie un tableau avec un résultat par nœud, refuse les méthodes non sûres et est réservé à `super_admin` ; un `node_id` désactivé renvoie **409 `node_disabled`** (revue §9).
14. Suite verte : `go test -C api ./...`, `pnpm test`, `pnpm lint`, e2e `nodes.spec.ts`.

## 13. Questions ouvertes (RÉSOLUES vs v2.1)

1. **Référence CP** : ✅ **VALIDÉE et INCLUSE en phase 2** (revue §10, spike validé). Les `modifiedIndex` de l'Admin API et de la Control API sont égaux pour une même ressource. Mécanisme principal de détection de drift.
2. **Chemin de la sonde de trafic** : la racine `/` suffit-elle, ou faut-il un champ `gateway_probe_path` pour les opérateurs ayant une route de health dédiée ? → À décider en phase 2 selon les retours.
3. **TLS interne** : faut-il supporter une CA personnalisée ou un `skip verify` par nœud ? → Reste ouvert pour extension future (hors v1).
4. **Niveau de rôle exact** de R1 : ✅ **RÉSOLU** (revue §2). `super_admin` seul pour la gestion des nœuds, confirmé dans le code (`handlers/instance.go:343`). *Amendé 2026-12-02 : lecture des états par tout rôle sur l'instance (`/cluster`) et test de route sur un nœud ouvert à qui peut tester la route.*
5. **Dérive de config et `Degraded`** : l'orange sur dérive confirmée est-il souhaité en v1, ou faut-il d'abord en faire un simple avertissement ? → ✅ **DÉCIDÉ** : dérive confirmée dégrade le cluster (`cluster_health=degraded`), car c'est un problème opérationnel réel.
6. **Multi-réplicas** : un cache par réplica suffit-il, ou faut-il un état partagé ? → ✅ **ACCEPTÉ** : cache par réplica suffit en v1, risque documenté (charge × N).

## 14. Résumé des corrections v3.0 (intégration revue)

Cette spec v3.0 intègre **tous les points valides** de la revue technique du 2026-10-09 :

**Bloquants résolus (§1-4 revue) :**
- ✅ Champs Instance existants clarifiés (§3.8 nouveau)
- ✅ RBAC verrouillé à `super_admin` (§5.3, question ouverte supprimée)
- ✅ Garde réseau SSRF explicitée, loopback pour e2e (§5.4)
- ✅ `cluster_health` séparé de `instance.status` (§3.4, enum existant préservé)

**Sémantique durcie (§5-9 revue) :**
- ✅ `critical` : canal trafic down (§3.4)
- ✅ `config.state` par type + cumul (§3.5)
- ✅ Champs toujours émis si > 0 (§5.6)
- ✅ Rappel calculé serveur (§4, `disabled_reminder`)
- ✅ 409 pour nœud désactivé (§7)

**Validation spike (§10-14 revue) :**
- ✅ Référence CP prioritaire (§3.5, mécanisme principal)
- ✅ Provider etcd explicite (§2 non-objectifs)
- ✅ Healthcheck `not_measured` (§3.6)
- ✅ TLS `tls_error` (§3.3, §5.5)
- ✅ Faux drifts : ordre JSON (§3.5, spike validé)

**Mineurs (revue) :**
- ✅ `node_count` → `nodes_active_count`
- ✅ Décodage streaming (§5.5)
- ✅ E2E sur vrais nœuds (§8)
- ✅ `disabled_at` en transaction (§4)
- ✅ Multi-réplicas documenté (§11)

**Résultat** : spec technique complète, alignée avec l'existant, sémantique cohérente, prête pour implémentation phase 1.
