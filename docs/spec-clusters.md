# Spec : instances et clusters APISIX, avec et sans Kubernetes

**Statut** : validée le 2026-12-08 · **Ticket** : GitHub #476

Cette spec couvre les étapes 3 à 6 du plan. Elle complète la [spec de supervision des nœuds](spec-dp-node-supervision-v3.0-FINAL.md) (« spec v3.0 ») et remplace sa règle du cluster standard (§3.7). Le reste de la spec v3.0 ne change pas.

## 1. L'essentiel

Le dashboard gère trois types de déploiement, sur des serveurs classiques comme sur Kubernetes. Un même dashboard peut gérer les deux à la fois.

| Type | Ce que c'est | Sans Kubernetes | Avec Kubernetes |
|---|---|---|---|
| **Instance standard** | Un seul APISIX | Fait | Rien à coder, à tester (étape 6) |
| **Cluster standard** | Plusieurs APISIX complets qui partagent la même base etcd | Surveillance faite ; le reste à l'étape 4 | Étapes 4 et 5 |
| **Cluster découplé** | Un control plane (CP) qu'on configure, et des data planes (DP) qui servent le trafic | Fait | Étape 5 |

Quatre nouveautés :

1. **Le type se choisit** en ajoutant une instance (§3.2).
2. **Un cadre** regroupe les serveurs d'un cluster standard dans la liste des instances (§3.1).
3. **La bascule** : si un serveur du cluster standard tombe, le dashboard configure le cluster par un autre (§4).
4. **Le DNS** : le dashboard trouve tout seul les serveurs d'un cluster à partir d'un nom DNS (§5). C'est ce qu'il faut sur Kubernetes, où les adresses changent à chaque déploiement.

Il n'y a pas de case « Kubernetes » : la seule différence est de saisir les serveurs à la main ou de les trouver par DNS.

### Choix validés

| # | Choix | Pourquoi |
|---|---|---|
| 1 | Le libellé « Multi-Node » devient « Decoupled cluster » | Un cluster standard a lui aussi plusieurs nœuds : « Multi-Node » ne les distingue plus |
| 2 | Le cadre est réservé aux clusters standard ; un cluster découplé reste sur une ligne | Le ticket demande que seul le CP apparaisse dans cette liste |
| 3 | Chaque serveur d'un cluster standard saisi à la main a sa propre clé d'administration ; le cluster n'en a pas (amendé 2026-12-15, remplace la clé commune) | Dans APISIX, la clé est dans le `config.yaml` de chaque serveur : une clé va avec une adresse. Avec le DNS, il reste une seule clé, celle du Service de l'Admin API |
| 4 | Le dashboard vérifie un serveur avant de configurer par lui (§4.2) | Sinon, un serveur branché sur un autre etcd recevrait les routes du cluster. Conséquence : la bascule ne marche pas tant que le cluster n'a ni route, ni service, ni upstream |
| 5 | Une Admin API ne peut pas être à la fois une instance et un serveur d'un cluster | Deux instances sur la même configuration auraient des droits séparés : un lecteur de l'une pourrait modifier l'autre |

### Vocabulaire

| Mot | Sens |
|---|---|
| **Serveur** ou **nœud** | Un APISIX qui fait partie d'un cluster (*node* à l'écran et dans le code) |
| **Admin API** | L'adresse par laquelle on configure APISIX, protégée par une clé (port 9180) |
| **Control API** | L'adresse que le dashboard lit pour surveiller un serveur, sans mot de passe (port 9090) |
| **Adresse du trafic** | Celle que les clients appellent (port 9080, `gateway_url` dans le code) |
| **Pod** | Un exemplaire d'APISIX sur Kubernetes |
| **Service** | Une adresse fixe devant des pods : chaque requête va vers l'un d'eux |
| **Service headless** | Un nom DNS qui donne l'adresse de chaque pod |

## 2. Ce qui ne change pas

- Les droits, les équipes et les ressources sont rangés par instance. Un cluster est **une seule** instance, donc ils sont les mêmes quel que soit le serveur utilisé.
- La surveillance ne fait que lire : aucune écriture ne part vers une Control API.
- Les nœuds et leurs adresses restent réservés au super admin. Les autres rôles voient les états, jamais les adresses.
- Les instances déjà enregistrées continuent de marcher, sans rien ressaisir. Une instance standard qui a déjà des nœuds, comme `cluster-standard`, devient d'elle-même un cluster standard.

## 3. Les écrans

### 3.1 La liste des instances

```
  Name               Instance Type       Admin API URL             Connectivity           Active
┌───────────────────────────────────────────────────────────────────────────────────────────────┐
│ ⌃ cluster-standard Standard cluster    http://gw1:9180           Healthy · 2/2 nodes     (●)  │
│    gw1                                 http://gw1:9180    Up     Healthy · In sync            │
│    gw1b                                http://gw1b:9180   Up     Healthy · In sync            │
└───────────────────────────────────────────────────────────────────────────────────────────────┘
  apisix-2           Standard            http://apisix-2:9180      Connected               ( )
  cluster-decoupled  Decoupled cluster   http://cp:9180            Healthy · 2/2 nodes     ( )
```

- La première ligne du cadre est le cluster, avec ses boutons d'aujourd'hui. Il n'a qu'un bouton « Active Manager » : modifier un serveur, c'est modifier tout le cluster.
- Chaque instance ou cluster est une carte, séparée de la suivante par un espace. Le cadre d'un cluster standard est plus marqué que celui des autres.
- Un cluster standard est fermé par défaut : seule sa ligne se voit, dans son cadre. La flèche à gauche de son nom montre ou cache ses serveurs ; le schéma ci-dessus le montre ouvert.
- Dessous, une ligne par serveur : son nom, son Admin API et si elle répond, son état, sa synchronisation. Un serveur désactivé est grisé.
- Le cadre n'a pas de bouton d'ajout : on ajoute, modifie ou supprime un serveur sur la page des nœuds du cluster, ouverte par l'icône « Manage nodes » de sa ligne. Cette page demande aussi l'Admin API du serveur.
- Un cluster sans serveur garde son cadre : le type est déclaré, il ne dépend plus du nombre de nœuds.
- La colonne Connectivity d'un cluster, standard ou découplé, montre deux états, comme l'Overview : celui de ses nœuds, et un badge rouge « Admin API unreachable » devant quand son Admin API ne répond pas (aucune, pour un cluster standard). Sans lui, un cluster dont les nœuds servent mais qu'on ne peut plus configurer restait tout vert.
- La liste se met à jour toutes les 30 secondes.

### 3.2 Ajouter une instance

Le formulaire ajoute une instance ou un cluster, jamais un serveur à un cluster existant (cela se fait sur sa page des nœuds, §3.1). Il pose jusqu'à deux questions :

1. **Deployment mode** : Standard instance, Standard cluster ou Decoupled cluster.
2. **Node discovery**, pour un cluster : Manual list (liste saisie à la main), ou Automatic: read from DNS (lue dans le DNS).

L'aide des champs Gateway URL et Control API URL suit le mode choisi : ce que l'adresse désigne dans ce mode, et à quoi elle sert.

Pour un cluster, le champ Gateway URL s'appelle **Cluster gateway URL** : c'est la seule adresse par laquelle les clients joignent le cluster (son load balancer, ou le Service de sa gateway sur Kubernetes), alors que la Gateway URL d'un nœud est celle de ce serveur seul. Le champ enregistré reste `gateway_url`.

L'Admin API URL et l'Admin Key d'un nouveau cluster standard saisi à la main se trouvent dans le cadre de son premier serveur, puisque ce sont les siennes. En modifiant un tel cluster, le formulaire ne demande pas de clé : elles se changent sur les nœuds (§4.1). Avec le DNS, la clé est demandée au niveau du cluster, et l'aide du champ dit qu'elle est la même dans tous les pods.

Aucune adresse de trafic n'est obligatoire, comme dans la spec du ticket #476 : ni la Gateway URL d'une instance standard, facultative avant les clusters, ni celle d'un nœud, ni le port du trafic avec le DNS, ni la Cluster gateway URL. L'aide du champ dit ce qu'on perd sans elle : le contrôle du trafic et le test de route. On peut effacer celle d'une instance : un test de route d'un cluster passe alors par défaut par le premier nœud testable, et « Instance Gateway » n'est pas proposé.

Le formulaire vérifie ce qu'il marque obligatoire (nom, Admin API URL, Admin Key à l'ajout) et montre d'un coup tout ce qui manque.

Pour un cluster découplé, le champ Control API URL n'est pas montré : l'instance est alors le CP, qui ne sert pas de trafic, et cette adresse n'est jamais lue. Celle déjà enregistrée est gardée.

| Choix | Ce qu'il faut saisir | Résultat |
|---|---|---|
| Instance standard | Comme aujourd'hui | Une instance |
| **Nouveau** cluster standard, à la main | Nom, Cluster gateway URL (facultative), et le premier serveur : nom, Admin API et sa clé, Control API, adresse du trafic (facultative) | Le cluster et son premier serveur |
| Cluster découplé, à la main | Comme aujourd'hui, sans Control API URL | Une instance ; ses DP s'ajoutent dans « Manage nodes » |
| Cluster standard ou découplé, par DNS | Comme aujourd'hui, plus le nom DNS (§5.1) | Une instance, dont les serveurs apparaissent seuls |

Rien n'est saisi deux fois : l'Admin API du cluster et sa clé servent aussi à son premier serveur, et la Control API du premier serveur sert aussi au cluster.

Si le cluster est créé mais pas son premier serveur (nom refusé, par exemple), le formulaire reste ouvert sur le serveur avec l'erreur, et ne recrée pas le cluster.

### 3.3 Modifier ou supprimer

| Action | Règle |
|---|---|
| Changer le type (Deployment mode) | Impossible dans le formulaire (amendé 2026-12-15) : le champ est grisé, et son aide dit de supprimer l'instance puis de l'ajouter de nouveau. L'API l'accepte toujours ; un cluster découplé → standard y est refusé tant qu'il a des nœuds. « Manage nodes » n'est pas proposé sur une instance standard, qui n'a pas de nœuds : en ajouter un en ferait un cluster sans prévenir |
| Serveurs à la main → DNS | Supprime du dashboard les serveurs déclarés, après confirmation |
| Supprimer le serveur dont l'Admin API est celle du cluster | La confirmation prévient qu'il faut en donner une autre au cluster |
| Mettre dans un cluster une instance déjà enregistrée | Refusé : il faut la supprimer du dashboard, puis l'ajouter au cluster. Ses équipes et ses droits sont à redonner |

### 3.4 Les autres pages

- **Manage nodes** : une colonne « Admin API » pour un cluster standard, et une mise à jour toutes les 30 secondes (aucune aujourd'hui). Avec le DNS, la liste est en lecture seule.
- **Nodes** (tous les rôles) : le titre « Data Plane Nodes » devient « Nodes », car il est faux pour un cluster standard. Le super admin y a un lien vers **Manage nodes** quand l'instance choisie est un cluster, standard ou découplé. Une instance standard, qui n'a pas de nœuds, s'y affiche elle-même : son nom et sa connexion.
- **Overview** : les mêmes libellés de type que la liste.
- Modifier un nœud en lui donnant un nom ou une adresse déjà pris affiche un message traduit (une phrase en anglais aujourd'hui).

## 4. Cluster standard

### 4.1 L'Admin API de chaque serveur

Chaque serveur a la sienne. Elle est **obligatoire dans les formulaires** pour chaque nœud d'un cluster standard saisi à la main, pas seulement le premier : sans elle, le dashboard ne pourrait pas configurer le cluster par ce serveur quand un autre tombe. L'API accepte toujours un serveur sans Admin API : il est surveillé, mais ne sert pas à configurer. Les DP d'un cluster découplé n'en ont pas.

**Une Admin API, une clé.** Chaque serveur a sa clé, saisie à côté de son Admin API et obligatoire avec elle, dans les formulaires comme dans l'API (400 `admin_key_required`). Une clé n'est envoyée qu'à l'adresse de son serveur.

| Cas | Règle |
|---|---|
| Modifier un nœud sans saisir de clé | La clé enregistrée est gardée, si son Admin API ne change pas d'adresse. Si elle en change, la clé est redemandée (400 `admin_key_required`) : sinon l'ancienne partirait vers la nouvelle adresse |
| Lire un nœud | La clé n'est dans aucune réponse, même pour le super admin |
| L'Admin API du cluster | C'est celle d'un de ses serveurs, et sa clé est celle de ce serveur : changer l'une change l'autre |
| Donner au cluster l'Admin API d'un autre de ses serveurs | Il prend la clé de ce serveur |
| Lui donner une adresse qui n'est celle d'aucun serveur | Refusé (409 `admin_api_not_a_node`) : ajouter d'abord le serveur. L'API l'accepte si la clé est donnée avec |
| Donner au cluster une autre clé que celle du serveur | Refusé (409 `admin_key_of_node`) : elle se change sur le nœud |
| Supprimer le serveur dont l'Admin API est celle du cluster | Le cluster garde l'adresse et sa clé, jusqu'à ce qu'on lui en donne une autre (§3.3) |
| Serveur enregistré avant cette règle, sans clé | Affiché « Key refused » et pas utilisé, sauf celui de l'Admin API du cluster. Le modifier demande sa clé |

Le dashboard vérifie toutes les 30 secondes qu'elle répond, par la même requête que « Test connection ».

| Affiché | Sens |
|---|---|
| **Up** | Elle répond ; le dashboard peut configurer par elle |
| **Down** | Elle ne répond pas |
| **Key refused** | Elle refuse la clé de ce serveur |
| **Not verified** | Elle répond, mais le dashboard n'a pas encore pu vérifier sa configuration |
| **Different configuration** | Elle n'a pas la même configuration que le cluster |
| — | Pas d'Admin API |

### 4.2 Vérifier un serveur avant de l'utiliser

Le dashboard compare les routes, services et upstreams que donnent les deux Admin API : mêmes identifiants, mêmes révisions. Il ne fait que lire.

| Résultat | À l'ajout du serveur | Ensuite, à chaque synchronisation (60 s) |
|---|---|---|
| Identiques | Vérifié | Reste vérifié |
| Différentes | **Ajout refusé** | Après deux écarts de suite, il ne sert plus à configurer |
| Impossible à dire : cluster encore vide, ou serveur arrêté | Ajouté, « Not verified » | Vérifié dès que la comparaison est possible |

Un serveur désactivé puis réactivé est vérifié de nouveau avant de servir : il a pu changer d'etcd entre-temps.

Le résultat est enregistré, pour que la bascule marche aussi après un redémarrage du dashboard. Le serveur dont l'Admin API est celle du cluster n'a pas besoin d'être vérifié : c'est à elle que les autres sont comparés.

### 4.3 La bascule

Le dashboard essaie l'Admin API du cluster, puis celles des serveurs activés et vérifiés, dans l'ordre d'ajout. Une adresse qui vient d'échouer passe en dernier jusqu'à ce qu'elle réponde de nouveau. Celle d'un serveur désactivé n'est pas utilisée, sauf si c'est celle du cluster : elle passe alors en dernier.

| Ce qui arrive | Lecture | Écriture (créer, modifier, supprimer) |
|---|---|---|
| Serveur injoignable dès le départ | Serveur suivant | Serveur suivant |
| Pas de réponse **après** l'envoi | Serveur suivant | **Pas de bascule** : « on ne sait pas si c'est enregistré, vérifiez avant de recommencer » |
| Réponse 502, 503 ou 504 | Serveur suivant | Erreur affichée |
| Autre erreur (400, 401, 404…) | Erreur affichée | Erreur affichée |
| Aucun serveur ne répond | Erreur, comme aujourd'hui | Erreur, comme aujourd'hui |

- Une écriture n'est jamais rejouée : elle a pu réussir, et la rejouer créerait une route en double.
- Quand il reste un autre serveur à essayer, le dashboard attend la connexion 3 secondes au plus (30 aujourd'hui).
- Le cluster reste « Connected » tant qu'une Admin API utilisable répond. Le cadre montre celle qui ne répond pas.
- Un développeur ne voit aucune différence : mêmes routes, mêmes équipes, mêmes droits.
- « Test connection » essaie seulement l'Admin API du cluster.

### 4.4 Ce qui est refusé

- Un serveur dont l'Admin API est déjà celle d'une autre instance ou d'un autre cluster, et l'inverse. « Save anyway » n'est pas proposé. Un cluster de serveurs ajoutés à la main est donc refusé lui-même si son Admin API est celle d'une autre instance : elle est celle de son premier serveur, et il resterait vide.
- Une Admin API sur un nœud de cluster découplé : un DP n'en a pas.
- Une adresse interdite aux nœuds (spec v3.0, §5.4) : la même garde réseau s'applique.

## 5. Serveurs trouvés par DNS

### 5.1 Le formulaire

| Champ | Exemple |
|---|---|
| Nom DNS et port de la Control API | `apisix-cluster-nodes.apisix.svc.cluster.local:9090`, ou `apisix-dp-nodes…` pour les DP d'un cluster découplé |
| Protocole | `http` (par défaut) ou `https` |
| Port du trafic, facultatif | `9080` : active le contrôle du trafic et le test d'une route sur un serveur |

Le bouton **Resolve** essaie le nom avant d'enregistrer : il montre les adresses trouvées et si chacune répond. Une seule adresse trouvée affiche un avertissement : c'est peut-être un Service ordinaire, qui envoie chaque requête à un pod différent.

### 5.2 Le fonctionnement

- Toutes les 30 secondes, le dashboard demande au DNS les adresses du nom. Chaque adresse est un serveur. Rien n'est enregistré.
- Un serveur ajouté apparaît seul, un serveur supprimé disparaît de la liste sans alerte : Kubernetes s'en occupe déjà.
- On ne peut ni ajouter, ni modifier, ni désactiver un de ces serveurs à la main.
- Au-delà de 50 adresses (`NODE_MAX_PER_INSTANCE`), les 50 premières sont surveillées et la page dit combien sont laissées de côté.
- Chaque adresse passe par la garde réseau des nœuds. En `https`, le certificat est vérifié avec le nom DNS.
- **La clé d'administration n'est jamais envoyée à une adresse trouvée par DNS.** Ces serveurs n'ont donc pas d'Admin API à eux, et la bascule (§4.3) ne les concerne pas : sur Kubernetes, l'Admin API est un Service, qui choisit lui-même un pod disponible. La clé est donc celle du Service, la même dans tous les pods.

### 5.3 Les alertes

| Situation | État du cluster | Raison |
|---|---|---|
| Le nom n'existe pas, ou le DNS ne répond pas | Critical | `dns_failed` |
| Le nom existe, mais sans aucune adresse | Critical | `dns_empty` |

Sur Kubernetes, un Service headless sans aucun pod n'a pas de nom : c'est `dns_failed`.

L'ancienne liste n'est pas réutilisée. Ces alertes s'affichent aussi pour un cluster standard : aujourd'hui, une instance standard sans nœud n'affiche pas d'état de cluster.

### 5.4 Les noms des serveurs

Le ticket identifie un serveur trouvé par son adresse, mais interdit de montrer les adresses aux simples lecteurs. Règle retenue : le dashboard fabrique un nom, par exemple `node-7f3a2c`.

| Qui | Voit |
|---|---|
| Tous les rôles de l'instance | Le nom et les états |
| Super admin | Aussi l'adresse |

Le nom vient de l'adresse et d'un secret : il reste le même tant que l'adresse ne change pas, et ne permet pas de la retrouver. Les erreurs d'un test de route ne montrent pas l'adresse non plus.

## 6. Kubernetes

### 6.1 Ce qu'on saisit dans le dashboard

| | Instance standard | Cluster standard | Cluster découplé |
|---|---|---|---|
| **APISIX** | 1 pod | Plusieurs pods | 1 pod CP, plusieurs pods DP |
| **Deployment mode** | Standard instance | Standard cluster | Decoupled cluster |
| **Admin API URL** | Service de l'Admin API | Service de l'Admin API | Service de l'Admin API du CP |
| **Gateway URL** (Cluster gateway URL pour un cluster) | Service du trafic | Service du trafic | Service du trafic des DP |
| **Nodes** | — | DNS : Service headless des pods | DNS : Service headless des pods DP |

### 6.2 Ce qu'il faut régler côté APISIX

Points relevés dans le chart Helm officiel 3.1.0 (APISIX 3.21), confirmés sur un vrai Kubernetes :

| Réglage | Par défaut dans le chart | Il faut |
|---|---|---|
| Accès à l'Admin API | Adresses locales seulement | Autoriser le dashboard |
| Control API | Écoute en local seulement | L'ouvrir, et n'y laisser entrer que le dashboard (NetworkPolicy) : elle n'a pas de mot de passe |
| Adresse de chaque pod | Pas de Service qui les donne | Un Service headless, qui montre aussi les pods pas encore prêts. En IPv4 ou en IPv6, pas les deux : chaque pod compterait deux fois |
| Interface intégrée d'APISIX | Activée | La désactiver : elle contourne les équipes et les rôles |
| etcd du chart | Réservé aux pods d'APISIX | Un etcd séparé pour le dashboard |

### 6.3 Ce qui sera livré

Dans `deploy/kubernetes/` : le dashboard et son etcd, les réglages Helm des trois types, le Service headless et la NetworkPolicy, et un mode d'emploi en anglais comme le reste de la documentation.

L'essai se fera sur un Kubernetes local, après accord et contrôle de la mémoire.

### 6.4 À savoir

- L'APISIX Ingress Controller n'est pas utilisé : les routes se créent dans le dashboard, et les certificats HTTPS s'y renouvellent à la main.
- L'exemple installe un seul exemplaire du dashboard : à plusieurs, chacun surveillerait tous les pods.
- Installé hors de Kubernetes, il peut configurer APISIX si l'Admin API est exposée, mais ne surveille les pods que s'il peut joindre leurs adresses.
- « Test connection » d'un upstream refuse les adresses privées. Sur Kubernetes, il faut donc presque toujours tester par une route.

## 7. Détails techniques

### 7.1 Données

**Instance**, nouveaux champs. Le champ `type` (`standard`, `decoupled`) ne change pas.

| Champ | Valeurs | Règle |
|---|---|---|
| `node_source` | `none`, `static`, `dns` | Absent d'un ancien enregistrement : `static` si l'instance est découplée ou a des nœuds, `none` sinon |
| `node_dns` | `hôte:port` | Obligatoire avec `dns`, absent sinon |
| `node_dns_scheme` | `http`, `https` | Avec `dns` ; `http` par défaut |
| `node_dns_gateway_port` | port | Avec `dns` ; facultatif |

| Affiché | `type` | `node_source` |
|---|---|---|
| Standard | `standard` | `none` |
| Standard cluster | `standard` | `static` ou `dns` |
| Decoupled cluster | `decoupled` | `static` ou `dns` |

**Nœud**, nouveaux champs :

| Champ | Règle |
|---|---|
| `admin_api_url` | Facultatif pour l'API, exigé par le formulaire ; cluster standard avec serveurs à la main seulement |
| `verified_admin_api_url` | Écrit par le dashboard seul. Le serveur est vérifié quand il est égal à `admin_api_url` : changer l'adresse annule donc la vérification |
| `verified_against` | Écrit par le dashboard seul : l'Admin API du cluster avec laquelle le serveur a été comparé. Changer celle du cluster annule donc la vérification de tous ses serveurs |

L'état de l'Admin API (`up`, `down`, `key_refused`, `not_verified`, `different`, `not_configured`) reste en mémoire, avec le reste de l'état du nœud.

### 7.2 API

| Endpoint | Changement |
|---|---|
| `POST /instances`, `PUT /instances/:id` | Acceptent `node_source` et les champs DNS. Quitter `static` avec des nœuds demande `drop_static_nodes: true`, sinon 409 `instance_has_nodes`. Une Admin API déjà prise par le serveur d'un cluster : 409 `admin_api_in_use` |
| `POST /instances/:id/nodes`, `PUT /instances/:id/nodes/:nodeId` | Acceptent `admin_api_url`. Nouveaux refus 409 : `different_configuration`, `admin_api_in_use`, `nodes_from_dns` (ajout à la main alors que la source est le DNS) |
| `POST /nodes/resolve` (nouveau, super admin) | Essaie un nom DNS. Le ticket le place sous `/instances/:id`, mais le formulaire en a besoin avant que l'instance existe |
| `GET /instances/health` (super admin) | Ajoute l'Admin API de chaque nœud et son état |
| `GET /overview`, `GET /instances/:id/cluster` | Toujours sans adresse ; nouvelles raisons `dns_failed` et `dns_empty` |
| Proxy vers APISIX | Nouveau code `write_outcome_unknown` (502) quand une écriture est partie sans réponse, pour tous les types d'instance |

### 7.3 Notes de réalisation

- **Savoir si une écriture est partie** : `httptrace` signale si les en-têtes ont été écrits. La bascule n'a lieu que s'ils ne l'ont pas été.
- **Vérification à l'ajout** : les listes sont relues une fois avant de refuser, pour ne pas prendre une écriture en cours pour un écart.
- **Aucun serveur ne répond** : l'erreur reste celle de l'Admin API du cluster, sans l'adresse des autres serveurs.
- **`dns_failed` ou `dns_empty`** : Go rend la même erreur dans les deux cas (« no such host »). Il faut lire le code de la réponse DNS (NXDOMAIN ou NOERROR).
- **Nom d'un nœud DNS** : `node-` suivi des 6 premiers caractères de HMAC-SHA256(secret JWT, id de l'instance + adresse), davantage si deux noms se ressemblent. C'est aussi son id. Le nom inverse (PTR) du ticket n'est pas utilisé : sur Kubernetes il contient l'adresse.
- **Nœud DNS qui quitte la liste** : son état et ses compteurs de synchronisation sont oubliés ; un test de route qui le vise répond 404 `node_not_found`.
- **DNS testable** : le résolveur est remplaçable dans les tests.

### 7.4 Préparation du code (étape 3)

Rien ne change pour l'utilisateur, sauf les corrections 4 et 5.

| # | Changement | Où |
|---|---|---|
| 1 | Une seule fonction pour lister les nœuds (2 aujourd'hui), où le DNS viendra se brancher | `services/node.go`, `services/node_poll.go` |
| 2 | Une seule fonction pour appeler l'Admin API (9 endroits aujourd'hui), où la bascule viendra se brancher | `handlers/proxy.go` (3), `handlers/service_route_count.go`, `services/overview.go`, `services/instance.go` (2), `services/maintenance_ownership.go`, `services/node_poll.go` |
| 3 | Ne plus surveiller une instance supprimée, oublier l'état d'un nœud supprimé | `services/node_poll.go` |
| 4 | Test de route sur un nœud : l'erreur montre son adresse à un développeur, et la réponse est lue sans limite de taille | `handlers/route_test_handler.go` |
| 5 | Synchronisation : avec une Admin API en `127.0.0.1` et les réglages par défaut, la comparaison est bloquée par la garde des nœuds | `services/node_poll.go` |

## 8. Critères d'acceptation

**Étape 3, préparation**

1. Tous les tests passent, et le dashboard se comporte comme avant.
2. Une instance supprimée n'est plus interrogée.
3. Un développeur qui teste une route sur un nœud arrêté ne voit pas son adresse.

**Étape 4, cluster standard**

4. La liste montre `gw1` et `gw1b` dans le cadre de `cluster-standard`, une fois ouvert par sa flèche ; `apisix-2` et `cluster-decoupled` restent sur une ligne.
5. On ajoute un serveur depuis la page des nœuds du cluster : aucune instance n'est créée.
6. **`gw1` arrêté, on crée quand même une route, par `gw1b`.** Redémarré, `gw1` a la route.
7. Un développeur voit les mêmes routes et garde les mêmes droits avant et après la bascule.
8. Un serveur branché sur un autre etcd est refusé à l'ajout.
9. Une connexion coupée pendant une écriture ne bascule pas et affiche l'avertissement.
10. La bascule marche aussi quand le dashboard redémarre pendant que `gw1` est arrêté.

**Étape 5, DNS**

11. Derrière un même nom DNS, passer de 2 à 3 puis à 1 serveur change la liste en une minute au plus, sans toucher au dashboard. Vrai pour un cluster standard et pour un cluster découplé.
12. Un nom qui n'existe pas met le cluster en « Critical » ; un nom sans adresse aussi, avec l'autre raison.
13. Un lecteur ne voit aucune adresse : ni dans la liste, ni dans les réponses de l'API, ni dans une erreur.
14. Un développeur teste une route sur un serveur trouvé par DNS.
15. Passer des serveurs à la main au DNS demande une confirmation.

**Étape 6, Kubernetes**

16. Les trois types marchent sur un Kubernetes local, avec APISIX 3.21.
17. Seul le dashboard peut joindre la Control API des pods.
18. Un pod ajouté ou supprimé se voit dans le dashboard en une minute au plus.

**À chaque étape** : `pnpm lint`, `pnpm build`, `pnpm test`, `go vet`, `go test -race`, les tests navigateur concernés, les textes dans les 5 langues, et l'affichage contrôlé sur un écran de 1280 px, en clair et en sombre.

## 9. Tests

| Type | Ce qui est vérifié |
|---|---|
| **Go** | Ordre de bascule et chaque ligne du tableau §4.3 ; vérification d'un serveur (identique, différent, vide, arrêté) ; anciens enregistrements sans `node_source` ; changement de source ; DNS avec un faux résolveur (adresses qui vont et viennent, plus de 50, adresse interdite, les deux erreurs) ; aucune clé envoyée à une adresse trouvée par DNS ; aucune adresse dans `/cluster`, `/overview` et les erreurs |
| **Interface** (Vitest) | Cadre, libellés de type, états de l'Admin API, formulaire selon les choix |
| **Navigateur** (Playwright) | Création d'un cluster avec son premier serveur, ajout d'un serveur par sa page des nœuds, cadre, liste DNS en lecture seule |
| **Essai réel** | Bascule sur `gw1` et `gw1b`, dont la démo locale ouvrira l'Admin API ; DNS avec plusieurs conteneurs Docker derrière un même nom ; Kubernetes local |

## 10. Hors périmètre et limites

- APISIX sans etcd (mode *standalone*), que le ticket exclut aussi.
- Trouver les serveurs par l'API de Kubernetes : le DNS suffit et ne demande aucun droit sur le cluster.
- La bascule entre plusieurs CP d'un cluster découplé : mettre un répartiteur de charge ou un Service Kubernetes devant eux, et enregistrer son adresse.
- Fusionner une instance déjà enregistrée dans un cluster.
- Tester nœud par nœud une route limitée à un nom de domaine (`host`) : la requête porte l'adresse du nœud, donc APISIX répond 404.
- La santé des upstreams d'un cluster standard reste lue sur un seul serveur (la Control API du cluster).

## 11. Écarts avec le ticket #476

À signaler dans la pull request.

| Sujet | Ticket | Ici |
|---|---|---|
| Nom d'un nœud DNS | Son adresse ou son nom inverse | Un nom fabriqué (§5.4) : le ticket interdit par ailleurs de montrer les adresses |
| `/nodes/resolve` | Sous `/instances/:id` | Hors de l'instance, qui n'existe pas encore |
| Ancien enregistrement sans `node_source` | `none` | `static` s'il a déjà des nœuds, sinon ils disparaîtraient |
| Cadre, Admin API par serveur, bascule | Non prévus | Ajoutés |
| Lien de gestion sur la page `/nodes` | Super admin, quand l'instance n'a pas de nœud | Super admin, pour tout cluster ; pas pour une instance standard, qui n'a pas de nœuds |
| Instance standard sur la page `/nodes` | « No nodes » | L'instance elle-même, avec sa connexion |
| Santé des upstreams par nœud | Prévue | Retirée (spec v3.0, §3.6) |
| État d'un nœud désactivé | Effacé | Dernier état connu gardé, en grisé (spec v3.0, §3.1) |
| Gestion des nœuds | Un onglet Nodes dans le tiroir de l'instance | Une page à part, `/instances/:id/nodes` (lien « Manage nodes » de la liste des instances), super admin seulement |
| Unicité du nom et de l'adresse | Transaction etcd comparant la révision du préfixe | Une clé d'index par nom et par adresse, posée seulement si elle n'existe pas (`PutJSONIfAbsent`) ; testé en concurrence |
| Avertissement « Service headless » | Toujours affiché sous le champ DNS | Une aide sous le champ, et l'avertissement quand **Resolve** ne trouve qu'une adresse (§5.1) |
| Taille maximale d'une liste lue | 8 MiB | 64 MiB, lue au fil de l'eau (spec v3.0, §5.5) |
| Adresses `100.64.0.0/10` | Non précisé | Autorisées, ou bloquées par `NODE_BLOCK_CGNAT` |
