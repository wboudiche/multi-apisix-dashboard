# 📋 Cahier de Recette - Phase 4 : Supervision des Nœuds Data Plane

**Version** : 1.0  
**Date** : 2026-10-11  
**Projet** : APISIX Dashboard - Multi-tenant  
**Phase** : Phase 4 - Data Plane Node Supervision

---

## 🎯 Objectif

Valider le bon fonctionnement de la fonctionnalité de **supervision des nœuds data plane** dans le Dashboard APISIX, incluant :
- Découverte de topologie (instances standard et découplées)
- Monitoring temps réel (badges de statut)
- Tests de routes sur les nœuds
- Gestion CRUD des nœuds
- Propagation de configuration du control plane aux data plane nodes

---

## 🏗️ Architecture de Test

### Instances APISIX Déployées

| Instance | Type | Admin API | Gateway | Control API | etcd |
|----------|------|-----------|---------|-------------|------|
| **standard-1** | Standard | :9180 | :9080 | :9090 | :2379 |
| **standard-2** | Standard | :9184 | :9084 | :9094 | :2380 |
| **decoupled-control** | Découplé (CP) | :9185 | - | - | :2381 |

### Nœuds Data Plane (Instance découplée)

| Nœud | Gateway | Control API | Description |
|------|---------|-------------|-------------|
| **decoupled-node-1** | :9081 | :9091 | Nœud data plane #1 |
| **decoupled-node-2** | :9082 | :9092 | Nœud data plane #2 |
| **decoupled-node-3** | :9083 | :9093 | Nœud data plane #3 |

### Services Dashboard

- **Backend API** : `http://localhost:9000`
- **Frontend UI** : `http://localhost:3000`

---

## 📝 Pré-requis

### Logiciels Requis

- ✅ Docker & Docker Compose
- ✅ Go 1.27+
- ✅ Node.js 20+ & pnpm
- ✅ Playwright

### Préparation de l'Environnement

```bash
# 1. Démarrer l'infrastructure Docker
cd e2e/phase4-test-env
./setup.sh

# 2. Démarrer le backend Dashboard (terminal 1)
cd ../../api
go run cmd/main.go

# 3. Démarrer le frontend Dashboard (terminal 2)
cd ../web
pnpm install
DEV_BACKEND_URL=http://127.0.0.1:9000 pnpm dev

# 4. Installer Playwright (terminal 3)
cd ../e2e/phase4-test-env/tests
npm install
npx playwright install
```

---

## 🧪 Scénarios de Test

### 📌 Test 1 : Ajout des Instances au Dashboard

**Objectif** : Enregistrer les 3 instances APISIX dans le Dashboard.

| # | Action | Résultat Attendu | Status |
|---|--------|------------------|--------|
| 1.1 | Naviguer vers `/instances` | Page instances visible | ⬜ |
| 1.2 | Cliquer "Create Instance" | Formulaire de création ouvert | ⬜ |
| 1.3 | Créer instance "standard-1"<br>- Nom : `standard-1`<br>- URL : `http://localhost:9180`<br>- Type : `standard` | Instance créée, message succès | ⬜ |
| 1.4 | Créer instance "standard-2"<br>- Nom : `standard-2`<br>- URL : `http://localhost:9184`<br>- Type : `standard` | Instance créée, message succès | ⬜ |
| 1.5 | Créer instance "decoupled-control"<br>- Nom : `decoupled-control`<br>- URL : `http://localhost:9185`<br>- Type : `decoupled` | Instance créée, message succès | ⬜ |
| 1.6 | Vérifier la liste des instances | 3 instances visibles avec types corrects | ⬜ |
| 1.7 | Vérifier les badges de santé | ClusterHealthBadge affiche online/offline | ⬜ |

**Commande Playwright** :
```bash
npx playwright test 01-instances.spec.ts
```

---

### 📌 Test 2 : Ajout des Nœuds Data Plane

**Objectif** : Attacher 3 nœuds data plane à l'instance découplée.

| # | Action | Résultat Attendu | Status |
|---|--------|------------------|--------|
| 2.1 | Cliquer sur instance "decoupled-control" | Détails instance affichés | ⬜ |
| 2.2 | Cliquer "Add Node" | Formulaire ajout nœud ouvert | ⬜ |
| 2.3 | Créer "decoupled-node-1"<br>- Nom : `decoupled-node-1`<br>- Control URL : `http://localhost:9091`<br>- Gateway URL : `http://localhost:9081` | Nœud créé, message succès | ⬜ |
| 2.4 | Créer "decoupled-node-2"<br>- Control URL : `http://localhost:9092`<br>- Gateway URL : `http://localhost:9082` | Nœud créé, message succès | ⬜ |
| 2.5 | Créer "decoupled-node-3"<br>- Control URL : `http://localhost:9093`<br>- Gateway URL : `http://localhost:9083` | Nœud créé, message succès | ⬜ |
| 2.6 | Vérifier topologie | 3 nœuds visibles, attachés à l'instance | ⬜ |
| 2.7 | Vérifier badges NodeStatusBadge | Tous nœuds "online" (en vert) | ⬜ |
| 2.8 | Vérifier compteur nœuds actifs | Affiche "3/3 active" ou similaire | ⬜ |

**Commande Playwright** :
```bash
npx playwright test 02-nodes.spec.ts
```

---

### 📌 Test 3 : Création d'Objets APISIX

**Objectif** : Créer des objets APISIX via le Dashboard et vérifier stockage dans etcd.

| # | Action | Résultat Attendu | Status |
|---|--------|------------------|--------|
| 3.1 | Créer un **upstream**<br>- Nom : `test-upstream`<br>- Type : `roundrobin`<br>- Node : `httpbin.org:80` | Upstream créé, visible dans liste | ⬜ |
| 3.2 | Créer un **service**<br>- Nom : `test-service`<br>- Upstream : `test-upstream` | Service créé, visible dans liste | ⬜ |
| 3.3 | Créer une **route**<br>- Nom : `test-route`<br>- URI : `/test`<br>- Method : `GET`<br>- Service : `test-service` | Route créée, visible dans liste | ⬜ |
| 3.4 | Créer un **consumer**<br>- Username : `test-consumer` | Consumer créé, visible dans liste | ⬜ |
| 3.5 | Activer un **plugin** sur la route<br>- Plugin : `limit-count`<br>- Count : 100, Time window : 60s | Plugin activé, visible sur route | ⬜ |
| 3.6 | Créer un **certificat SSL**<br>- SNI : `test.example.com` | SSL créé, visible dans liste | ⬜ |
| 3.7 | Créer une **règle globale**<br>- ID : `test-global-rule`<br>- Plugin : `cors` | Règle globale créée | ⬜ |
| 3.8 | Vérifier via Admin API | Objets stockés dans etcd | ⬜ |

**Commande Playwright** :
```bash
npx playwright test 03-apisix-objects.spec.ts
```

---

### 📌 Test 4 : Badges de Statut Temps Réel

**Objectif** : Vérifier que les badges de statut se mettent à jour en temps réel.

| # | Action | Résultat Attendu | Status |
|---|--------|------------------|--------|
| 4.1 | Vérifier ClusterHealthBadge | Tous instances affichent badge online | ⬜ |
| 4.2 | Vérifier NodeStatusBadge | Tous nœuds affichent badge online | ⬜ |
| 4.3 | Vérifier ConfigSyncBadge | Instance découplée affiche "synced" | ⬜ |
| 4.4 | Arrêter un nœud<br>`docker stop apisix-decoupled-node-1` | Badge passe à "offline" après polling | ⬜ |
| 4.5 | Vérifier compteur nœuds actifs | Affiche "2/3 active" | ⬜ |
| 4.6 | Redémarrer le nœud<br>`docker start apisix-decoupled-node-1` | Badge repasse à "online" | ⬜ |
| 4.7 | Vérifier timestamp "Last checked" | Timestamp se met à jour automatiquement | ⬜ |

**Commande Playwright** :
```bash
npx playwright test 04-badges.spec.ts
```

---

### 📌 Test 5 : Test de Routes sur les Nœuds

**Objectif** : Utiliser la fonctionnalité RouteTest pour tester des routes sur les nœuds data plane.

| # | Action | Résultat Attendu | Status |
|---|--------|------------------|--------|
| 5.1 | Ouvrir dialog "Test Route" | Dialog RouteTest visible | ⬜ |
| 5.2 | Sélectionner "decoupled-node-1" | Nœud sélectionné | ⬜ |
| 5.3 | Entrer chemin `/test`, méthode GET | Formulaire rempli | ⬜ |
| 5.4 | Cliquer "Execute Test" | Résultat affiché avec status 200 | ⬜ |
| 5.5 | Vérifier latence affichée | Latence en ms visible | ⬜ |
| 5.6 | Cliquer "View Body" | Corps de réponse affiché | ⬜ |
| 5.7 | Sélectionner tous les nœuds | 3 nœuds sélectionnés | ⬜ |
| 5.8 | Exécuter test sur tous nœuds | 3 résultats affichés | ⬜ |
| 5.9 | Comparer résultats | Tous nœuds retournent même status | ⬜ |
| 5.10 | Tester avec headers custom<br>- Header : `X-Custom: test` | Test exécuté avec header | ⬜ |
| 5.11 | Tester POST avec body<br>- Body : `{"key":"value"}` | Test POST exécuté correctement | ⬜ |

**Commande Playwright** :
```bash
npx playwright test 05-route-testing.spec.ts
```

---

### 📌 Test 6 : CRUD sur les Nœuds

**Objectif** : Valider les opérations de création, lecture, mise à jour et suppression des nœuds.

| # | Action | Résultat Attendu | Status |
|---|--------|------------------|--------|
| 6.1 | Créer nœud temporaire "test-node-temp"<br>- Control : `:9099`<br>- Gateway : `:9089` | Nœud créé, compteur passe à 4 | ⬜ |
| 6.2 | Cliquer sur le nœud créé | Détails nœud affichés | ⬜ |
| 6.3 | Vérifier statut nœud | Badge "offline" (pas de vraie instance) | ⬜ |
| 6.4 | Modifier Control URL → `:9098` | Modification enregistrée | ⬜ |
| 6.5 | Vérifier URL mise à jour | Nouvelle URL visible | ⬜ |
| 6.6 | Essayer créer doublon (même nom) | Erreur "duplicate" affichée | ⬜ |
| 6.7 | Essayer URL invalide | Erreur validation affichée | ⬜ |
| 6.8 | Supprimer "test-node-temp" | Nœud supprimé, compteur retourne à 3 | ⬜ |
| 6.9 | Vérifier nœud n'existe plus | Nœud absent de la liste | ⬜ |

**Commande Playwright** :
```bash
npx playwright test 06-node-crud.spec.ts
```

---

### 📌 Test 7 : Propagation de Configuration CP → DP

**Objectif** : Vérifier que les modifications de config sur le control plane se propagent aux nœuds data plane via etcd.

| # | Action | Résultat Attendu | Status |
|---|--------|------------------|--------|
| 7.1 | Créer route via Admin API<br>- URI : `/test-propagation`<br>- Upstream : `httpbin.org` | Route créée dans etcd | ⬜ |
| 7.2 | Attendre 5 secondes | Synchronisation etcd → nœuds | ⬜ |
| 7.3 | Tester route sur node-1 (`:9081/test-propagation`) | Status ≠ 404 (route active) | ⬜ |
| 7.4 | Tester route sur node-2 (`:9082/test-propagation`) | Status ≠ 404 (route active) | ⬜ |
| 7.5 | Tester route sur node-3 (`:9083/test-propagation`) | Status ≠ 404 (route active) | ⬜ |
| 7.6 | Vérifier cohérence | Tous nœuds retournent même status | ⬜ |
| 7.7 | Modifier upstream de la route<br>- Nouveau : `postman-echo.com` | Modification dans etcd | ⬜ |
| 7.8 | Attendre 5 secondes | Re-synchronisation | ⬜ |
| 7.9 | Re-tester sur tous nœuds | Tous utilisent nouveau upstream | ⬜ |
| 7.10 | Vérifier ConfigSyncBadge | Badge affiche "synced" | ⬜ |
| 7.11 | Supprimer la route | Route supprimée d'etcd | ⬜ |
| 7.12 | Attendre 5 secondes | Suppression propagée | ⬜ |
| 7.13 | Re-tester sur tous nœuds | Tous retournent 404 (route n'existe plus) | ⬜ |
| 7.14 | Mesurer latence propagation | Latence < 10 secondes | ⬜ |

**Commande Playwright** :
```bash
npx playwright test 07-config-propagation.spec.ts
```

---

## 🚀 Exécution Complète de la Recette

### Lancer Tous les Tests

```bash
cd e2e/phase4-test-env/tests
npx playwright test
```

### Lancer un Test Spécifique

```bash
npx playwright test 01-instances.spec.ts
npx playwright test 02-nodes.spec.ts
# etc.
```

### Mode Debug

```bash
npx playwright test --debug
```

### Générer un Rapport HTML

```bash
npx playwright test
npx playwright show-report
```

---

## ✅ Critères de Validation

### Succès Global

- ✅ **Tous les tests Playwright passent** (7/7 suites)
- ✅ **Couverture fonctionnelle** : 100% des features Phase 4 testées
- ✅ **Aucune régression** sur les phases précédentes

### Métriques de Performance

- ⚡ **Propagation config** : < 10 secondes
- ⚡ **Latence test route** : < 500ms par nœud
- ⚡ **Polling badges** : 30 secondes max

### Qualité

- 🎯 **Badges temps réel** : Mise à jour automatique visible
- 🎯 **Cohérence multi-nœuds** : Tous nœuds servent même config
- 🎯 **Gestion erreurs** : Messages d'erreur clairs et utiles

---

## 🐛 Gestion des Anomalies

### Procédure en Cas d'Échec

1. **Capturer les logs** :
   ```bash
   docker-compose logs > logs.txt
   ```

2. **Capturer la trace Playwright** :
   ```bash
   npx playwright show-trace trace.zip
   ```

3. **Prendre des screenshots** :
   - Automatiques en cas d'échec
   - Manuels : `await page.screenshot({ path: 'screenshot.png' })`

4. **Documenter l'anomalie** :
   - Test en échec
   - Étape exacte
   - Résultat attendu vs obtenu
   - Logs et traces

5. **Créer une issue GitHub** avec les éléments ci-dessus

---

## 📊 Résultats de la Recette

### Tableau de Synthèse

| Test | Total Scénarios | Passés | Échoués | Bloqués | Taux Succès |
|------|----------------|--------|---------|---------|-------------|
| Test 1 - Instances | 7 | | | | % |
| Test 2 - Nœuds | 8 | | | | % |
| Test 3 - Objets APISIX | 8 | | | | % |
| Test 4 - Badges | 7 | | | | % |
| Test 5 - Route Testing | 11 | | | | % |
| Test 6 - CRUD Nœuds | 9 | | | | % |
| Test 7 - Propagation | 14 | | | | % |
| **TOTAL** | **64** | | | | **%** |

### Signature

- **Testeur** : _______________
- **Date** : _______________
- **Statut** : ⬜ Validé  ⬜ Refusé  ⬜ Validé avec réserves

---

## 📚 Références

- [README.md](./README.md) - Instructions détaillées
- [Spécification Phase 4](../../docs/phase4-spec.md)
- [Rapport Tests Frontend](../../.agents/tasks/test-report-frontend-RESUME.md)
- [Rapport Tests Backend](../../.agents/tasks/test-report-backend-RESUME.md)

---

**Document généré le** : 2026-10-11  
**Version Playwright** : Latest  
**Version APISIX** : 3.x  
**Version Dashboard** : Phase 4
