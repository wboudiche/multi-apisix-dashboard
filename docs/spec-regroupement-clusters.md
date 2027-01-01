# Spec : clusters regroupés par département ou par région, et refonte des écrans

**Statut** : proposition du 2026-12-25, à valider · **Ticket** : GitHub #494 · **Maquettes** : [docs/design/clusters](design/clusters/README.md)

Cette spec complète la [spec des clusters](spec-clusters.md) et la [spec de supervision des nœuds](spec-dp-node-supervision-v3.0-FINAL.md) (« spec v3.0 »). Elle ne change ni la surveillance, ni la bascule, ni les droits.

« Instance » désigne ici tout ce qui s'ajoute dans la page Instances : une gateway seule, un cluster standard ou un cluster découplé. « Groupe » désigne un département ou une région.

## 1. L'essentiel

1. **Le super admin choisit dans Settings** comment ranger les clusters : par département (par défaut) ou par région. Ce choix vaut pour tout le dashboard et pour tous les utilisateurs. Il tient aussi la liste des groupes.
2. **Chaque instance appartient à un groupe au plus**, choisi à l'ajout ou à la modification. Le formulaire propose d'office le groupe par défaut. Les nœuds suivent leur cluster : ils n'ont pas de groupe à eux.
3. **Trois écrans sont refaits** avec des cartes : Overview, Instances et la page Nodes d'un cluster. Chaque carte dit son état en un mot, et la cause quand il y a un problème.

### Ce qui change par rapport au ticket

| Le ticket dit | La spec retient | Pourquoi |
|---|---|---|
| Les régions sont le seul regroupement, pas de département | Département **ou** région, un seul à la fois pour tout le dashboard, au choix dans Settings | Discuté après la rédaction du ticket. Les écrans restent simples, ce que le ticket demande |
| Question ouverte : région en texte libre ou en liste ? | Une liste tenue dans Settings | Décidé après la rédaction du ticket. Une liste évite aussi « Europe West » et « europe-west » côte à côte |
| La table garde ses colonnes actuelles, plus City | Les colonnes de la maquette (§4.1) | Le ticket et sa maquette se contredisent. Celles de la maquette tiennent à l'écran et ne perdent aucune information |
| Chaque carte est un lien | Seule la carte d'un cluster est un lien, vers sa page Nodes | Une gateway seule n'a pas de page à elle (§4.4) |

Le ticket est à mettre à jour ; le README des maquettes l'est depuis la PR 1. Le premier et les deux derniers points sont à confirmer.

### Choix

| # | Question | Réponse | État |
|---|---|---|---|
| 1 | Comment regrouper ? | Un seul regroupement pour tout le dashboard, choisi dans Settings, département par défaut | Retenu, à confirmer |
| 2 | Un cluster dont un nœud a une configuration différente est-il « Healthy » ou « Degraded » ? | « Degraded », comme dans le code actuel (spec v3.0 §3.4). La maquette montre « Healthy » pour `cluster-standard` | Retenu |
| 3 | Où mène la carte d'une gateway seule ? Elle n'a pas de page à elle | Nulle part : elle n'est pas cliquable et n'a pas de flèche à droite, comme aujourd'hui | Retenu, à confirmer |
| 4 | Le groupe est-il obligatoire à l'ajout ? | Non : il est rempli d'office, et peut être changé ou vidé. L'instance va alors dans « Unassigned » | Retenu |
| 5 | Garde-t-on la ville ? | Oui, en mode région seulement, en texte libre et facultative | Retenu |

Deux solutions ont été écartées :

- **Choisir région ou département pour chaque instance.** Les écrans mélangeraient les deux, et une instance rangée par département serait « Unassigned » dans la vue par région alors que l'on sait où elle est.
- **Une région et un département à la fois, avec une vue pour chacun.** Un champ et un bouton de plus, pour un besoin qui n'est pas établi. Les données le permettent si ce besoin apparaît (§5.1).

## 2. Les groupes

### 2.1 L'onglet de Settings

Nouvel onglet **Clusters grouping**, réservé au super admin :

```
  Group clusters by   (•) Department   ( ) Region

  Departments
  ↑ ↓  [ Payments       ]   ★ Default     2 instances    🗑
  ↑ ↓  [ Retail         ]   ☆             1 instance     🗑
  + Add a department
                                                    [ Save ]
```

- L'écran montre la liste du mode choisi. L'autre liste est conservée.
- Un des groupes est celui **par défaut** (★). Le premier créé l'est d'office. S'il est supprimé, le premier de la liste le remplace.
- **Changer de mode n'efface rien.** Chaque instance garde le groupe qu'elle avait dans l'autre mode, et le retrouve si l'on revient en arrière. Avant l'enregistrement, l'écran dit combien d'instances seront dans « Unassigned », sauf si la liste de ce mode est encore vide.
- L'ordre de la liste est celui des écrans.
- Un nom est obligatoire, fait 64 caractères au plus et est unique dans sa liste, sans tenir compte des majuscules ni des espaces autour. Une liste contient 100 groupes au plus.
- Renommer un groupe ne touche à aucune instance : elles retiennent son identifiant, pas son nom.
- Un groupe qui contient des instances ne se supprime pas. L'écran nomme ces instances, à déplacer d'abord, et les relit à chaque refus : un autre admin peut les avoir déplacées.
- Si les instances n'ont pas pu être lues, l'écran le dit : leur nombre par groupe peut manquer ou être ancien.
- Si un autre admin a enregistré entre-temps, l'enregistrement est refusé et l'écran propose de recharger. Ce qui a été saisi reste à l'écran tant que le rechargement n'a pas réussi ; s'il échoue, l'écran le dit.

### 2.2 Le formulaire d'une instance

- Un champ suit le nom, pour les trois types de déploiement : **Department** ou **Region** selon le mode (liste). Il n'est pas obligatoire.
- **En mode région seulement**, un champ **City** le suit (texte, 64 caractères au plus, facultatif). En mode département, la ville n'est ni demandée ni affichée, sur aucun écran. Celle déjà enregistrée est conservée et revient avec le mode région.
- À l'ajout, le groupe par défaut est déjà choisi. On peut en choisir un autre ou vider le champ.
- À la modification, le champ montre ce qui est enregistré. Une instance sans groupe reste sans groupe : le formulaire n'en ajoute pas un sans le dire.
- Si le groupe choisi vient d'être supprimé, l'enregistrement est refusé une fois. Le champ passe à « Unassigned » : on peut en choisir un autre ou enregistrer sans groupe.
- À la modification, le groupe et la ville ne sont envoyés que s'ils ont été changés. Le groupe enregistré peut avoir été ajouté par un autre admin et ne pas être encore connu du formulaire : renvoyé tel qu'il s'affiche, il serait effacé.
- Seul le super admin ajoute une instance aujourd'hui. C'est donc lui qui choisit le groupe, et cela ne change pas.
- Tant que la liste est vide, le champ est remplacé par un lien vers Settings, et l'ajout reste possible.
- « Add an instance in Payments » ouvre le même formulaire, avec ce groupe déjà choisi.

### 2.3 L'affichage

- Les pages sont groupées selon le mode choisi dans Settings. Un bouton passe à la liste complète : « By department » (ou « By region ») et « All instances ». Le choix est retenu dans le navigateur.
- Ce bouton range les cartes autrement. **Il n'en cache aucune** : une panne doit se voir dans les deux affichages.
- Les instances sans groupe sont dans **Unassigned**, en dernier. Ce groupe n'apparaît que s'il n'est pas vide.
- Tant que la liste est vide, les pages montrent la liste complète, sans bouton ni « Unassigned ».
- Un groupe vide apparaît sur Instances, avec sa ligne d'ajout, mais pas sur Overview.
- Dans un groupe, les instances gardent l'ordre actuel : la plus récente d'abord.
- L'en-tête d'un groupe donne son nom, les villes de ses instances (mode région, trois au plus), leur nombre et combien demandent attention.

## 3. Les états

Chaque état est une icône et un mot, jamais une couleur seule. Le calcul est au même endroit pour les trois écrans.

### 3.1 Une instance

La première ligne qui convient s'applique :

| Situation | État | Cause affichée |
|---|---|---|
| Gateway seule, l'Admin API répond | Healthy | – |
| Gateway seule, l'Admin API ne répond pas ou mal | Unreachable | La raison actuelle (`healthReason`) |
| Gateway seule, pas lue à temps | Not checked | La raison actuelle |
| Cluster, aucun nœud ne sert le trafic, ou problème de DNS (`critical`) | Unreachable | `cluster_reason` en mots |
| Cluster, un nœud en panne ou dégradé | Degraded | « dp2 unreachable for 4 min » |
| Cluster, un nœud a une configuration différente | Degraded | « gw1b config differs for 2 min » |
| Cluster, les nœuds vont bien mais l'Admin API ne répond pas | Degraded | « The Admin API does not answer » |
| Cluster, aucun nœud encore vérifié, ou tous désactivés | Not checked | La raison |
| Cluster, tout va bien | Healthy | – |

Quand plusieurs nœuds ont un problème, la carte nomme le plus grave et ajoute « +2 ».

Le backend n'envoie pas l'état des nœuds d'un cluster à un utilisateur qui n'est pas super admin. Écrire « Healthy » lui cacherait une panne. Pour lui, toutes les cartes et l'anneau disent donc seulement ce qui est su : **Connected**, **Disconnected** ou **Not checked**, l'état de l'Admin API, comme aujourd'hui.

### 3.2 Un nœud

Chaque nœud activé compte dans une seule catégorie, la première qui convient : **Unreachable**, **Degraded**, **Not checked**, **Config drift**, **Healthy**. Un nœud désactivé est grisé et n'est pas compté.

- **Answering** = Healthy + Config drift + Degraded. C'est aussi le sens de « up » dans « 1 of 2 data planes up », qui ne compte pas le control plane.
- Le control plane d'un cluster découplé compte comme un nœud. Son état est celui de son Admin API.
- Dans un cluster standard, le serveur enregistré est déjà un des nœuds : il n'est pas compté deux fois.
- Une gateway seule n'a pas de nœud. Elle ne compte que dans l'anneau « Gateway health ».

Les libellés sont ceux des maquettes : « In sync » dans l'anneau d'Overview, « Healthy » dans celui de la page Nodes. Sur Overview, un nœud qui répond mais dont la configuration n'a pas encore été comparée compte dans « Not checked », pas dans « In sync ».

Les maquettes n'ont pas de ligne « Degraded » ni « Not checked » dans l'anneau des nœuds. Ces lignes s'ajoutent seulement quand leur nombre n'est pas nul, sinon le total serait faux.

### 3.3 Les durées

« for 4 min » s'affiche seulement si le dashboard a vu le changement d'état. Ces dates sont en mémoire : après un redémarrage, un nœud déjà en panne s'affiche « Unreachable », sans durée, plutôt qu'avec une durée fausse.

## 4. Les écrans

### 4.0 Fidélité aux maquettes

**L'écran doit être le plus proche possible des maquettes** : mêmes zones, mêmes tailles, mêmes couleurs, mêmes icônes, mêmes textes. Les mesures viennent de [styles.css](design/clusters/styles.css), pas d'une estimation : largeur des colonnes, espaces, arrondis, polices, ombres et effet au survol. Le menu et l'en-tête du dashboard ne changent pas.

Chaque PR d'écran est vérifiée ainsi : la page affiche les données de démonstration de la maquette, elle est capturée à 1440 px et à 390 px, puis comparée côte à côte avec la capture de référence. Toute différence qui n'est pas dans ce tableau est un défaut à corriger.

| Écart voulu | Raison |
|---|---|
| « By department » et les textes qui suivent le mode | Choix 1 |
| Pas de ville en mode département | Choix 5 |
| `cluster-standard` est « Degraded », pas « Healthy » | Choix 2 |
| Pas de bouton « Open » ni de flèche pour une gateway seule | Choix 3 |
| La cause reste visible quand la carte se replie | Le ticket demande qu'un cluster dégradé dise pourquoi sur sa carte ; la maquette la cache sous 1180 px |
| Une petite icône « Refresh » à côté de « checked 12 s ago » | La page actuelle permet de relire tout de suite |
| La table montre la cause sous l'état | La maquette ne la donne que sur les cartes ; la ligne garde la même hauteur |
| Une flèche ouvre les serveurs d'un cluster standard dans la table | Fonction actuelle, absente de la maquette |

Les cas que les maquettes ne montrent pas (nœud désactivé, plus de 8 nœuds, cluster vide, chargement, échec, onglet Settings, champs du formulaire) reprennent les mêmes composants.

### 4.1 Instances (super admin)

**En haut** : le titre, une phrase qui suit le mode (« grouped by department » ou « grouped by region »), « Add instance », la recherche, et deux boutons à deux positions :

| Bouton | Positions | Par défaut |
|---|---|---|
| Rangement | By department (ou By region) / All instances | Groupé |
| Présentation | **Cards / Table** | Cards |

Les deux se combinent : quatre affichages possibles. Chaque choix est retenu dans le navigateur.

**La carte**, de gauche à droite :

| Zone | Cluster | Gateway seule |
|---|---|---|
| Icône à gauche | `hub-outline` (découplé) ou `lan-outline` (standard) | `dns-outline` |
| Nom | Le nom ; « Current » si c'est l'instance courante ; « Disabled » si elle est désactivée. La description s'affiche au survol | De même |
| Sous le nom | Type, et ville en mode région | De même |
| État | Icône et mot ; la cause en dessous (§3.1) | De même |
| Nœuds | « 1 of 2 data planes up » (découplé) ou « 2 of 2 servers up » (standard), puis une pastille par nœud | « One gateway, no nodes to supervise » |
| Admin API | L'adresse | L'adresse |
| Actions | « Manage nodes », crayon, menu ⋮ | Crayon, menu ⋮ |

- Le menu ⋮ contient « Make current », « Test connection » et « Delete ». Le bouton « Open » de la maquette disparaît.
- **L'icône à gauche** dit le type du premier coup d'œil : gris neutre, dans un carré arrondi de 42 px. Elle ne change pas de couleur avec l'état, qui a son propre badge. Elle est décorative : le type est écrit sous le nom. La même icône sert sur Overview, sur Instances et en tête de la page Nodes.
- Le fond est ambre pour Degraded et rose pour Unreachable.
- **Les pastilles** : le control plane d'abord, puis les nœuds par nom. Chacune montre l'icône de l'état et le nom ; l'état en mots s'affiche au survol. Un clic ouvre la page Nodes sur ce nœud. Un nœud désactivé est grisé, avec le rappel actuel s'il l'est depuis longtemps.
- Un cluster peut avoir 50 nœuds. La carte en montre 8, les nœuds en panne d'abord s'il y en a plus, puis « +42 », qui ouvre la page Nodes.
- Une ligne en pointillé termine chaque groupe pour y ajouter une instance. Elle n'existe ni dans la table, ni en liste complète, ni dans « Unassigned ».

**La table** suit la maquette, pas les colonnes actuelles :

| Colonne | Contenu | Remplace aujourd'hui |
|---|---|---|
| Instance | Nom, « Current », « Disabled », type en dessous | Name, Instance Type, Enabled, Active Manager |
| Health | Icône, mot, cause en dessous | Connectivity |
| Nodes | « 1 of 2 data planes up » ou « single gateway » | – |
| City | La ville, en mode région seulement | – |
| Admin API | L'adresse | Admin API URL |
| Actions | Crayon et menu ⋮, qui contient aussi « Manage nodes » | Actions |

- Une ligne de titre sépare les groupes. Elle disparaît en liste complète.
- La flèche d'un cluster standard ouvre toujours ses serveurs, avec l'état de leur Admin API. Sur la page Instances, c'est le seul endroit qui le montre.

**La recherche** porte sur le nom et l'adresse des instances et de leurs serveurs. Elle agit sur les cartes et sur la table, masque les groupes sans résultat, et dit quand rien ne correspond.

### 4.2 Nodes (super admin)

- **En-tête** : fil d'Ariane avec le groupe, icône du type, nom, état, et une phrase : « 1 of 2 data planes up · dp1 serves the traffic ». À partir de quatre nœuds qui servent le trafic, elle donne leur nombre et non leurs noms.
- **Boutons** : « Check all » et « Add data plane » (découplé) ou « Add server » (standard). « Check all » lance les tests existants, quelques-uns à la fois.
- **Trois panneaux** : l'anneau des nœuds ; Placement (groupe, ville en mode région, forme) ; Checks (intervalles et dernier contrôle).
- **Une carte par nœud** : le control plane d'abord, marqué « Reference », puis les nœuds par nom. Pour un cluster standard, « Reference » est le serveur dont l'Admin API est celle du cluster.

| Zone | Control plane | Nœud |
|---|---|---|
| Icône à gauche | `hub-outline` | `dns-outline` |
| Nom | « Control plane », « Reference » | Nom, rôle (Data plane ou Server), description |
| État | Icône, mot, « answered 6 s ago » | De même ; en panne, « for 4 min, since 22:16 » |
| Config et plugins | Nombre de routes et nombre de plugins | Config (In sync, Config drift…) et Plugins (Same, Different) |
| Adresses | Admin API | Control API ; en plus, pour un serveur d'un cluster standard, l'Admin API et son état |
| Actions | Tester ; le crayon ouvre le formulaire de l'instance | Tester, crayon, menu ⋮ : Details, Disable ou Enable, Delete |

- L'adresse Gateway d'un nœud n'est pas sur la carte, comme sur la maquette. Elle reste dans le tiroir de détail, qui l'affiche déjà. Si c'est elle qui ne répond pas, le diagnostic de la carte la donne.
- Un clic sur la carte d'un nœud ouvre le tiroir de détail actuel, avec la liste des différences et « Test propagation ». La carte du control plane n'est pas cliquable.
- **Un nœud en panne** porte son diagnostic dans sa carte, avec « Check now » et « Disable ».
- **Un nœud désactivé** est grisé, avec la date et le rappel actuels.
- Les explications actuelles restent : aide sur Gateway, State et Config, message selon le type de cluster, message quand il n'y a aucun nœud.
- Nœuds trouvés par DNS : pas de bouton pour ajouter, modifier, désactiver ou supprimer.

Le nombre de plugins du control plane (« 23 » dans la maquette) n'est lu nulle part aujourd'hui : il faut le demander à son Admin API. Une aide au survol dit que « Same » compare les nœuds entre eux, pas avec ce nombre.

### 4.3 Overview (tous les rôles)

- **En-tête** : « 5 instances in 3 departments · 2 issues · checked 12 s ago », le bouton de rangement et une petite icône « Refresh ». « Issues » compte les instances Degraded ou Unreachable. Les pages se relisent toutes les 30 s, comme aujourd'hui.
- **Trois panneaux** : Gateway health, Nodes, et Resources by department ou by region selon le mode. En liste complète, le troisième montre une barre par instance.
- **La carte** : icône, nom, type et ville (mode région), état et cause, pastilles des nœuds (§4.1), nombre de routes, de services et d'upstreams, et la flèche pour un cluster. Ni adresse, ni action. La phrase « 1 of 2 data planes up » n'y est pas, comme sur la maquette.
- **Pas de table** ici : « Cards / Table » n'existe que sur Instances.
- Les nombres des panneaux sont calculés à partir des cartes, donc ils s'additionnent toujours. Un nombre qui n'a pas pu être lu s'affiche « – », et la phrase actuelle sur les gateways non comptées reste.
- Les encarts actuels « ALL CLEAR », « STABLE » et « System config » disparaissent : ils ne disent pas ce qu'ils ont vérifié.

Ce que voit un utilisateur qui n'est pas super admin :

| Élément | Aujourd'hui | Après |
|---|---|---|
| Nom de chaque instance et état de son Admin API | Oui | Oui, avec son groupe, et sa ville en mode région (§3.1) |
| Nœuds de son instance courante | Oui (carte Cluster) | Oui, sans changement |
| Nœuds des autres instances, anneau des nœuds | Non | Non |
| Total des routes, services, upstreams | Oui | Oui |
| Ces nombres par instance ou par groupe | Non | Non : ils diraient ce que contient une instance où il n'a aucun rôle |
| Adresses, actions | Non | Non |

Ses cartes ne sont pas des liens : la page Nodes d'un cluster est réservée au super admin.

### 4.4 Règles communes

- **La carte d'une instance est un lien seulement si elle ouvre une page** : celle d'un cluster, pour le super admin, mène à sa page Nodes. Toute la carte est alors cliquable, avec une flèche à droite sur Overview. Les nœuds et les boutons restent des cibles à part, au clavier aussi.
- La carte d'une gateway seule n'a ni flèche, ni effet au survol, ni curseur de lien : rien ne laisse croire qu'on peut cliquer.
- « Make current » est grisé pour une instance désactivée, comme l'interrupteur actuel.
- « Needs attention », dans le titre d'un groupe, compte les instances Degraded ou Unreachable. S'il n'y en a pas et que toutes sont Healthy, le titre dit « all healthy ».
- Les colonnes sont alignées d'une carte à l'autre. Comme dans les maquettes, les cartes se replient sous 1180 px, les panneaux et la table sous 900 px. La page ne défile jamais sur le côté.
- Pendant le chargement, l'écran montre un squelette. Un échec s'affiche comme un échec, jamais comme une liste vide.
- Les textes existent dans les cinq langues. Chaque phrase qui nomme un groupe a une version « département » et une version « région » : l'accord n'est pas le même partout.

## 5. Détails techniques

### 5.1 Données

Le mode et les deux listes tiennent dans une seule clé etcd, `/config/instance_grouping`. L'unicité, l'ordre et la suppression se vérifient donc en une écriture (`UpdateJSON`, qui refuse d'écraser une modification faite entre-temps).

```go
type InstanceGrouping struct {
    Mode        string          `json:"mode"`        // department (défaut) ou region
    Departments []InstanceGroup `json:"departments"` // dans l'ordre d'affichage
    Regions     []InstanceGroup `json:"regions"`     // de même
    Revision    int             `json:"revision"`    // +1 à chaque enregistrement
}
type InstanceGroup struct {
    ID   string `json:"id"` // donné par le backend
    Name string `json:"name"`
    // Sur un seul groupe de chaque liste.
    Default bool `json:"default,omitempty"`
}
```

| Structure | Champs ajoutés | PR |
|---|---|---|
| `Instance` | `department_id`, `region_id`, `city` | 1 |
| `InstanceHealth` | `department_id`, `region_id`, `city` | 2 |
| `InstanceHealth` | `resources` (chaque nombre absent s'il n'a pas été lu) | 4 |
| `NodeStatusCache`, `InstanceNodeHealth` | `state_since`, `drift_since` | 2 |
| `NodeStatusCache` | `failed_checks`, `config.compared_at`, `plugins.compared_at` | 3 |
| Réponse de `/instances/:id/cluster` | `reference_plugins`, le nombre de plugins du control plane, absent s'il n'a pas été lu | 3 |
| Réponse de `/instances/:id/cluster` | `poll_interval_seconds`, `sync_interval_seconds` | 3 |

Une instance a donc deux champs, un par mode, et un seul est affiché. C'est ce qui permet de changer de mode sans rien perdre, et d'ajouter plus tard une vue pour chacun sans migration.

Aucune migration : une instance sans groupe dans le mode choisi, ou dont le groupe n'existe plus, se lit « Unassigned ». Le groupe par défaut n'est pas donné aux instances déjà enregistrées : ce serait affirmer une chose que personne n'a choisie.

### 5.2 API

| Appel | Rôle | Effet |
|---|---|---|
| `GET /api/v1/settings/instance-grouping` | Tout utilisateur connecté | Le mode et les deux listes |
| `PUT /api/v1/settings/instance-grouping` | Super admin | Remplace le tout. Les deux listes sont obligatoires, même vides. Un groupe sans `id` est créé, un groupe absent est supprimé. `default` désigne le groupe par défaut, même s'il vient d'être ajouté |
| `POST` et `PUT /api/v1/instances` | Super admin | Acceptent `department_id`, `region_id` et `city`. À la création, un champ absent reste vide : seul le formulaire propose le groupe par défaut. Le formulaire n'envoie que les champs du mode choisi, et à la modification que ceux qui ont été changés. À la modification, un champ absent ne change rien et une valeur vide efface |

| Code d'erreur | Statut | Cas |
|---|---|---|
| `group_name_required`, `group_name_too_long`, `group_name_duplicate`, `too_many_groups`, `invalid_grouping_mode` | 422 | Liste refusée ; la réponse dit laquelle |
| `group_in_use` | 409 | Suppression d'un groupe qui contient des instances ; la réponse les nomme |
| `grouping_changed` | 409 | `revision` n'est plus la bonne |
| `unknown_group` | 400 | Sur une instance : `department_id` ou `region_id` inconnu. Vérifié seulement quand il change |
| `unknown_group` | 422 | Dans le `PUT` du regroupement : un groupe envoyé avec un `id` qui n'est pas dans la liste enregistrée, ou qui y est deux fois |
| Sans code | 400 | Dans le `PUT` du regroupement : `departments` ou `regions` absent. Sur une instance : une ville de plus de 64 caractères, que le formulaire ne laisse pas saisir |

### 5.3 Ce qui manque aujourd'hui

- **Nombres par instance** : `refreshOverview` les lit déjà, mais n'en garde que la somme. Il suffit de les conserver, sans appel de plus aux gateways.
- **Durées et nombre d'échecs** : rien ne les retient. Le poller les écrit quand l'état change. Seuls ses contrôles planifiés comptent dans « 8 checks in a row ».
- **Dernière valeur connue des plugins** : la maquette montre « Same at 22:15 » pour un nœud en panne. Aujourd'hui `runSchemaCycle` remplace cette valeur par « unknown ». Il faut la garder, avec sa date.
- **Intervalles de contrôle** : ils sont dans la configuration du backend (`NODE_POLL_INTERVAL`, `NODE_SYNC_INTERVAL`), sans être envoyés à l'interface.

## 6. Plan de réalisation

Quatre PR, dans cet ordre, chacune depuis `main` à jour et livrable seule. Seule la dernière ferme #494.

### PR 1 – Les groupes : Settings et formulaire

`feat(instance): assign instances to a department or a region (#494)`

| Étape | Fichiers |
|---|---|
| 1. Modèle, clé etcd, champs de `Instance` | `api/internal/models/models.go` |
| 2. Service : lecture, enregistrement, validations, groupe utilisé | `api/internal/services/instance_grouping.go` (nouveau) |
| 3. Handler et routes | `api/internal/handlers/settings.go`, `api/cmd/main.go` |
| 4. `department_id`, `region_id` et `city` à la création et à la modification | `api/internal/handlers/instance.go` |
| 5. Client et cache partagé | `src/apis/instance-grouping.ts` (nouveau), `src/apis/instances.ts`, `src/apis/queries.ts` |
| 6. Onglet Settings | `src/components/page-slice/settings/InstanceGroupingTab.tsx` (nouveau), `tabs.ts`, `src/routes/settings/index.tsx`, `src/styles/global.css` |
| 7. Champs du formulaire | `src/routes/instances/-InstanceFormModal.tsx`, `src/routes/instances/index.tsx` |
| 8. Textes, cinq langues | `src/locales/*/common.json` |
| 9. Documentation | cette spec, `docs/design/clusters/README.md`, `CLAUDE.md` |

**Tests**
- Go : doublon à la casse près, même nom permis dans les deux listes, groupe par défaut supprimé, changement de mode aller et retour sans perte (ville comprise), renommage, ordre conservé, groupe utilisé, deux enregistrements en même temps, groupe inconnu, liste absente, ancien enregistrement sans groupe, refus pour les autres rôles.
- Vitest : onglet, champ City présent en mode région et absent en mode département, formulaire prérempli à l'ajout et non à la modification, groupe non touché conservé à la modification même s'il est inconnu du formulaire ou si le mode change entre-temps, groupe supprimé entre-temps, échec d'un rechargement, lecture partie avant l'enregistrement, instances illisibles ou déplacées entre-temps, formulaire sans aucun groupe, onglet absent pour un admin d'instance.
- Playwright : créer un département, le voir proposé à l'ajout, en changer, échouer à supprimer celui qui sert, le renommer, passer en mode région puis revenir.

### PR 2 – La page Instances

`feat(instance): show instances as cards grouped by department or region (#494)`

| Étape | Fichiers |
|---|---|
| 1. `state_since`, `drift_since` | `models.go`, `services/node_poll.go`, `services/node_sync.go`, `services/cluster_health.go` |
| 2. Groupe et ville dans la santé | `handlers/instance.go`, `services/overview.go` |
| 3. Règles du §3 et regroupement, en fonctions pures | `src/utils/instance-state.ts`, `src/utils/instance-groups.ts` (nouveaux) |
| 4. Composants partagés aux mesures de `styles.css` : carte, icône à gauche, état, pastille de nœud, en-tête de groupe, boutons à deux positions, squelette | `src/components/instance-card/` (nouveau) |
| 5. Page : cartes, table, recherche, boutons, lignes d'ajout | `src/routes/instances/index.tsx`, à découper en fichiers préfixés par `-` |
| 6. Couleurs manquantes, repli sous 1180 et 900 px | `src/styles/global.css` |
| 7. Fond des boutons principaux en `#CC2E2E`, **sur toutes les pages** du dashboard, dans un commit à part | `src/main.tsx` |
| 8. Comparaison avec `instances-*.png` et `instances-table-*.png` (§4.0) | – |

**Tests**
- Go : la date ne change que si l'état change, et reste vide après un redémarrage.
- Vitest : chaque ligne du §3.1, icône de chaque type, carte d'un cluster cliquable et celle d'une gateway seule non, instance désactivée, villes, « Unassigned » en dernier, recherche, 50 nœuds sur une carte, colonnes de la table avec et sans City.
- Playwright : les deux modes, la liste complète qui montre les mêmes instances, ajout prérempli, cartes et table, choix retenus après rechargement, serveurs d'un cluster standard ouverts dans la table, 390 px sans défilement sur le côté.

### PR 3 – La page Nodes

`feat(instance): redesign the nodes page with one card per node (#494)`

| Étape | Fichiers |
|---|---|
| 1. `failed_checks`, `compared_at`, dernière valeur connue, intervalles, plugins du control plane | `models.go`, `services/node_poll.go`, `services/node_sync.go`, `handlers/cluster.go`, `cmd/main.go` |
| 2. Anneau partagé | `src/components/HealthRing.tsx` (nouveau) |
| 3. En-tête et panneaux | `src/routes/instances/$id.nodes/index.tsx`, `-NodesSummary.tsx` (nouveau) |
| 4. Cartes et diagnostic | `-NodeCard.tsx` (nouveau) |
| 5. « Check all » | `src/routes/instances/$id.nodes/index.tsx` |
| 6. Comparaison avec `nodes-*.png` (§4.0) | – |

**Tests**
- Go : le compteur d'échecs repart à zéro au premier succès, un test manuel ne le change pas, les intervalles sont ceux de la configuration.
- Vitest : ordre des cartes, contenu de chaque carte, diagnostic avec l'adresse Gateway quand elle est en cause, nœuds DNS sans modification, nœud désactivé non compté.
- Playwright : control plane en premier, diagnostic d'un nœud éteint, « Disable » depuis la carte.

### PR 4 – L'Overview

`feat(overview): group instances by department or region with health rings (#494)`

| Étape | Fichiers |
|---|---|
| 1. `resources` par instance, retiré pour les autres rôles que super admin | `models.go`, `services/overview.go` |
| 2. Lecture et contrôle de la réponse | `src/apis/overview.ts` |
| 3. Panneaux et cartes | `src/routes/overview/index.tsx`, `src/components/ResourcesByGroup.tsx` (nouveau) |
| 4. Démo : deux départements affectés | `deploy/demo/register-instances.sh` |
| 5. Suppression du code et des textes devenus inutiles | `src/locales/*/common.json`, composants |
| 6. Comparaison avec `overview-*.png` (§4.0) | – |

**Tests**
- Go : nombre illisible absent et non zéro, réponse d'un viewer sans nombres par instance ni nœuds.
- Vitest : les panneaux égalent la somme des cartes, cas d'une instance non lue, jamais « Healthy » pour un viewer.
- Playwright : regroupement, cause visible sur la carte d'un cluster dégradé, vue d'un viewer.

### Tests Playwright existants à adapter

Les pages changent, donc ces tests aussi : `e2e/pom/admin.ts`, `instances.admin`, `instances.control-url`, `instances.guard-shape`, `instances.not-a-gateway`, `instances.one-read`, `header.instance-health`, `nodes`, `overview`, `overview.uncounted`, `response-boundary`. Chacun est adapté dans la PR qui change sa page. Ce qu'il vérifie est conservé.

### Risques

| Risque | Réponse |
|---|---|
| Un état différent entre les cartes, l'en-tête et la page Nodes | Une seule fonction pour les trois (§3), testée ligne par ligne |
| Une adresse ou un nombre montré à un mauvais rôle | Un test Go par rôle sur le contenu exact de la réponse |
| La carte entière cliquable gêne les boutons ou le clavier | Le lien couvre la carte, les boutons passent au-dessus ; vérifié au clavier dans Playwright |
| `main` avance pendant les quatre PR | PR courtes, l'une après l'autre |

## 7. Critères d'acceptation

1. Le super admin choisit département ou région pour tout le dashboard. Revenir au mode précédent rend tous les groupes d'avant.
2. Il ajoute, renomme, ordonne et supprime des groupes, et désigne celui par défaut. Un groupe utilisé ne se supprime pas.
3. À l'ajout d'un cluster, le groupe par défaut est déjà choisi. On peut le changer ou le vider, à l'ajout comme à la modification. Aucun nœud n'a de groupe. La ville n'est demandée et affichée qu'en mode région.
4. Une instance d'avant cette version apparaît dans « Unassigned » et reste modifiable.
5. Overview et Instances sont groupées selon ce mode et passent à la liste complète, qui montre les mêmes instances.
6. Chaque état est une icône et un mot. Un cluster dégradé dit pourquoi sur sa carte.
7. Les nombres des panneaux sont la somme des cartes affichées.
8. La page Nodes montre le control plane en premier, et le diagnostic d'un nœud en panne dans sa carte.
9. Un viewer ne voit ni adresse, ni action, ni le contenu d'une instance où il n'a pas de rôle.
10. À 390 px, aucune des trois pages ne défile sur le côté.
11. À 1440 et 390 px, chaque page est identique à sa maquette, aux écarts du §4.0 près.

## 8. Hors périmètre

- Voir les clusters par région et par département en même temps (§1), un troisième type de groupe.
- Un groupe par nœud, des groupes dans des groupes, une carte du monde.
- Des droits par région ou par département : les rôles restent par instance.
- L'historique des pannes : les durées ne survivent pas à un redémarrage (§3.3).
