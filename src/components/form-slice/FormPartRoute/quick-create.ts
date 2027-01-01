/**
 * Licensed to the Apache Software Foundation (ASF) under one or more
 * contributor license agreements.  See the NOTICE file distributed with
 * this work for additional information regarding copyright ownership.
 * The ASF licenses this file to You under the Apache License, Version 2.0
 * (the "License"); you may not use this file except in compliance with
 * the License.  You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
import { parseToNodes } from '@/components/form-slice/FormPartUpstream/node-rows';
import type { APISIXType } from '@/types/schema/apisix';
import { type Restriction, RESTRICTION_PLUGIN, writeRestriction } from '@/utils/auth-clients';
import { upstreamFromServer } from '@/utils/openapi-import';

import { RoutePostSchema, type RoutePostType } from './schema';
import { UPSTREAM_CUSTOM } from './util';

/** Where a route made on the quick route page sends its requests. */
export type QuickDestination =
  | { kind: 'url'; url: string }
  | { kind: 'upstream'; upstreamId: string }
  | { kind: 'service'; serviceId: string }
  /** A copy's destination left as the original's (the duplicate page). */
  | { kind: 'same' };

/**
 * The authentication the quick page offers: a key for an application, a username
 * and a password for a person or an internal tool. The others take settings
 * of their own, and are added in the advanced form.
 */
export const QUICK_AUTH_PLUGINS = ['key-auth', 'basic-auth'] as const;
export type QuickAuthPlugin = (typeof QUICK_AUTH_PLUGINS)[number];

/**
 * How a route asks for a Keycloak token: a client made with the route, or one
 * that already exists. The plugin is written when the route is saved, since
 * a client's secret is known only once Keycloak has made it.
 */
export type KeycloakChoice =
  | { kind: 'create'; idpId: string; suffix: string; validation: 'jwks' | 'introspection' }
  | { kind: 'reuse'; uuid: string };

/**
 * Who may call the route: anyone, or the clients of one authentication. Its
 * settings are its defaults, or the ones the route's service gives it: the
 * route's own replaces the service's, so a header the service named would be
 * lost to an empty one.
 */
export type QuickAccess =
  | { plugin: null }
  | { plugin: 'openid-connect'; keycloak: KeycloakChoice }
  | {
      plugin: QuickAuthPlugin;
      restriction: Restriction;
      config?: Record<string, unknown>;
      /**
       * The consumer-restriction the route's service holds, which the
       * route's own replaces: the choice starts from it, and a route that
       * lets every client through has to say so, or the service's holds.
       */
      inheritedRestriction?: unknown;
    };

/** The quick page's answers: what a route needs, and nothing it can do without. */
export type QuickRoute = {
  path: string;
  methods: string[];
  host: string;
  name: string;
  status: 0 | 1;
  destination: QuickDestination;
  /** None: anyone, as a route is without an authentication plugin. */
  access?: QuickAccess;
  /** None: as many calls as come. */
  rateLimit?: QuickRateLimit;
  /** None: the request goes to the backend as it came. */
  override?: QuickOverride;
  /**
   * A copy's priority: the original's until changed (#488). Two routes on one
   * path are told apart by it. None on a new route, which takes APISIX's 0.
   */
  priority?: number;
};

/**
 * The request sent to the backend, as the advanced form's Request Override
 * section writes it - the same section, so the two offer the same options.
 */
export type QuickOverride = {
  /** The proxy-rewrite the section holds; empty when nothing is changed. */
  rewrite: ProxyRewrite;
  /**
   * The proxy-rewrite of the service the route goes through, when it has
   * one: a route's plugin replaces the service's of the same name whole, so
   * the override is laid over it rather than in its place - or a base path
   * the service puts in front of every request would be lost.
   */
  inherited?: Record<string, unknown>;
};

type ProxyRewrite = Record<string, unknown> & {
  host?: string;
  uri?: string;
  regex_uri?: string[];
  headers?: { set?: Record<string, string>; add?: Record<string, string>; remove?: string[] };
};

/** A header's name, as HTTP spells a token. */
const HEADER_NAME = /^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/;
/**
 * A host name or address, with a port or not: no scheme, no path. APISIX's
 * own pattern for proxy-rewrite's host, so what passes here passes there.
 */
const HOST_NAME = /^[0-9a-zA-Z.-]+(:\d{1,5})?$/;

/**
 * The service's proxy-rewrite, as a route's is laid over it: none when the
 * service has switched it off - copied, its _meta would switch the route's
 * off with it - its own _meta left to the service, and its headers in the
 * add/set/remove shape, APISIX's older flat one read as headers set.
 */
const serviceRewrite = (inherited: Record<string, unknown> | undefined): ProxyRewrite => {
  if (!inherited) return {};
  const meta = inherited._meta as { disable?: unknown } | undefined;
  if (meta?.disable === true) return {};
  const rest = { ...inherited } as ProxyRewrite;
  delete rest._meta;
  const headers = rest.headers as Record<string, unknown> | undefined;
  if (headers && !['add', 'set', 'remove'].some((k) => k in headers)) {
    rest.headers = { set: headers as Record<string, string> };
  }
  return rest;
};

/**
 * The proxy-rewrite a route needs: the address's base path, put in front of
 * every request, and what the override changes, over the service's own.
 * A path the override rewrites is its own, in place of the base path's and
 * the service's. Undefined for none.
 */
export const requestRewrite = (
  override: QuickOverride | undefined,
  basePath?: string
): Record<string, unknown> | undefined => {
  const raw = override?.rewrite ?? {};
  if (!basePath && Object.keys(raw).length === 0) return undefined;
  // Trimmed as posted: the gateway's pattern for a host has no room for a
  // space a paste left behind.
  const mine: ProxyRewrite = { ...raw, ...(typeof raw.host === 'string' && { host: raw.host.trim() }) };
  const ownPath = mine.uri !== undefined || mine.regex_uri !== undefined;
  const inherited = serviceRewrite(override?.inherited);
  if (ownPath) {
    delete inherited.uri;
    delete inherited.regex_uri;
  }
  // The service's headers go on as it had them, under the ones changed here.
  const theirs = inherited.headers ?? {};
  const ours = mine.headers ?? {};
  const headers = {
    ...theirs,
    ...ours,
    ...((theirs.set || ours.set) && { set: { ...theirs.set, ...ours.set } }),
    ...((theirs.remove || ours.remove) && {
      remove: [...new Set([...(theirs.remove ?? []), ...(ours.remove ?? [])])],
    }),
  };
  return {
    ...inherited,
    ...(basePath && !ownPath && basePathRewrite(basePath)),
    ...mine,
    ...(Object.keys(headers).length > 0 && { headers }),
  };
};

/** The windows a quick route's calls are counted over, in seconds. */
export const RATE_WINDOWS = { second: 1, minute: 60, hour: 3600, day: 86400 } as const;
export type RateWindow = keyof typeof RATE_WINDOWS;

/**
 * At most `count` calls each `per`, counted for each caller: each client when
 * `byClient` - a service that asks who calls makes the route know its clients
 * too - or when the route itself asks; each IP address otherwise.
 */
export type QuickRateLimit = { count: number; per: RateWindow; byClient?: boolean };

/**
 * The limit-count a limit comes to. Counted for each client when the route
 * asks who calls - the gateway knows the consumer by the time limit-count
 * runs, below the authentication plugins - and for each IP address when it
 * does not. Counted on each gateway node, with no Redis to share the count.
 */
export const rateLimitPlugins = (
  limit: QuickRateLimit | undefined,
  byClient: boolean
): Record<string, Record<string, unknown>> => {
  if (!limit) return {};
  return {
    'limit-count': {
      count: limit.count,
      time_window: RATE_WINDOWS[limit.per],
      key_type: 'var',
      key: byClient ? 'consumer_name' : 'remote_addr',
      rejected_code: 429,
      policy: 'local',
    },
  };
};

/** Whether the access makes the gateway know the caller as a consumer. */
const isConsumerAccess = (access: QuickAccess | undefined): boolean =>
  !!access?.plugin && (QUICK_AUTH_PLUGINS as readonly string[]).includes(access.plugin);

/**
 * The plugins an access comes to: the authentication with its defaults, and
 * the consumer-restriction when only the clients picked may call - the same
 * two the advanced form writes from the same choice.
 */
export const accessPlugins = (
  access: QuickAccess | undefined
): Record<string, Record<string, unknown>> => {
  if (!access?.plugin || access.plugin === 'openid-connect') return {};
  const { plugin, restriction, config, inheritedRestriction } = access;
  return {
    [plugin]: { ...config },
    ...restrictionPlugin(restriction, inheritedRestriction),
  };
};

/**
 * The consumer-restriction a choice of clients comes to, on a route whose
 * service may hold one of its own.
 *
 * - Only the clients picked: an allow-list, keeping how the service's
 *   answers a client turned away - its rejection code and message.
 * - Every client: nothing, unless the service restricts; then the service's,
 *   switched off for this route. A route's plugin replaces its service's, and
 *   the gateway checks a plugin's settings even switched off, so it is the
 *   service's own that is switched off rather than an empty one.
 * - A restriction the quick page cannot show - the service's deny-list, by
 *   method, by group: nothing, so the service's holds as it is.
 */
/**
 * What of the service's restriction an allow-list of the route's keeps: how
 * it answers a client turned away, and nothing else. Not its _meta - one
 * switched off or on a filter would open the route, and a priority above the
 * authentication's would refuse every call - nor a deny-list besides.
 */
const answerSettings = (inherited: unknown): Record<string, unknown> => {
  if (!inherited || typeof inherited !== 'object') return {};
  const { rejected_code, rejected_msg } = inherited as Record<string, unknown>;
  return {
    ...(rejected_code !== undefined && { rejected_code }),
    ...(rejected_msg !== undefined && { rejected_msg }),
  };
};

const restrictionPlugin = (
  restriction: Restriction,
  inherited: unknown
): Record<string, Record<string, unknown>> => {
  if (restriction.mode === 'only') {
    const allowList = writeRestriction(answerSettings(inherited), restriction.names);
    return allowList ? { [RESTRICTION_PLUGIN]: allowList } : {};
  }
  if (restriction.mode === 'custom' || !inherited || typeof inherited !== 'object') return {};
  const service = inherited as Record<string, unknown>;
  const meta = service._meta && typeof service._meta === 'object' ? service._meta : {};
  return { [RESTRICTION_PLUGIN]: { ...service, _meta: { ...meta, disable: true } } };
};

/** The timeouts the wizard starts a new upstream with. */
export const WIZARD_TIMEOUT = { connect: 6, send: 6, read: 6 };

/** Where the add page keeps a route being written, and restores it from. */
export const ROUTE_DRAFT_KEY = 'apisix-route-draft';

/**
 * What the add page's form starts from. A draft replaces these rather than
 * being merged into them, so a draft handed to the page carries them too.
 */
export const ROUTE_ADD_DEFAULTS: RoutePostType = {
  name: '',
  uri: '/*',
  status: 1,
  methods: ['GET', 'POST', 'PUT', 'DELETE'],
  upstream_id: UPSTREAM_CUSTOM,
  upstream: {
    type: 'roundrobin',
    scheme: 'http',
    nodes: [],
    timeout: WIZARD_TIMEOUT,
  },
  plugins: {},
};

/**
 * A name for a route not named yet: its method and path when it has one
 * method, its path when it has several or all of them - a list of four
 * methods in front of every name is noise. Empty until there is a path.
 */
export const proposeRouteName = (methods: string[], path: string): string => {
  const p = path.trim();
  if (!p) return '';
  return methods.length === 1 ? `${methods[0]} ${p}` : p;
};

/**
 * Why an address cannot be a route's destination, as a key under
 * form.validation; undefined when it can. The same reading as the OpenAPI
 * import's servers, so an address one accepts the other does too.
 */
export const destinationUrlError = (url: string): string | undefined => {
  const value = url.trim();
  if (!value) return 'form.validation.destinationRequired';
  if (!upstreamFromServer(value)) return 'form.validation.destinationUrl';
  // Only where the backend is becomes the route: credentials, a query or a
  // fragment would be dropped without a word, and a $ in the path would be
  // read by proxy-rewrite as a reference to what it matched.
  const parsed = new URL(value);
  if (parsed.username || parsed.password || parsed.search || parsed.hash || parsed.pathname.includes('$')) {
    return 'form.validation.destinationUrlPlain';
  }
  return undefined;
};

/**
 * The quick page's answers as the wizard's form holds them: what is posted from
 * the quick page, and what the wizard starts from when the quick page hands over to
 * it. One shape for both, so a route made on the quick page is the route the
 * wizard would have made from the same answers.
 */
export const quickRouteToForm = (q: QuickRoute): RoutePostType => {
  const host = q.host.trim();
  const form: RoutePostType = {
    name: q.name.trim() || proposeRouteName(q.methods, q.path),
    uri: q.path.trim(),
    status: q.status,
    plugins: {
      ...accessPlugins(q.access),
      ...rateLimitPlugins(q.rateLimit, !!q.rateLimit?.byClient || isConsumerAccess(q.access)),
      ...withRewrite(requestRewrite(q.override)),
    },
    ...(q.methods.length > 0 && { methods: q.methods as RoutePostType['methods'] }),
    ...(host && { host }),
  };

  // Nothing picked yet is no destination, rather than an empty id the
  // wizard would read as one and the gateway would refuse.
  const d = q.destination;
  if (d.kind === 'upstream') return d.upstreamId ? { ...form, upstream_id: d.upstreamId } : form;
  if (d.kind === 'service') return d.serviceId ? { ...form, service_id: d.serviceId } : form;
  if (d.kind === 'same') return form;

  const built = upstreamFromAddress(d.url);
  if (!built) return form;
  return {
    ...form,
    upstream_id: UPSTREAM_CUSTOM,
    upstream: built.upstream as RoutePostType['upstream'],
    plugins: { ...form.plugins, ...withRewrite(requestRewrite(q.override, built.basePath)) },
  };
};

const withRewrite = (
  rewrite: Record<string, unknown> | undefined
): Record<string, Record<string, unknown>> => (rewrite ? { 'proxy-rewrite': rewrite } : {});

/**
 * The upstream an address makes - the importer's reading of a server, with
 * the wizard's timeouts and nodes in the list shape its node rows edit - and
 * the path the backend's API lives under. Null for what cannot be one.
 */
export const upstreamFromAddress = (url: string) => {
  const built = upstreamFromServer(url.trim());
  if (!built) return null;
  const { nodes, ...upstream } = built.upstream;
  return {
    upstream: {
      ...upstream,
      nodes: parseToNodes(nodes as APISIXType['UpstreamNodeListOrObj']),
      timeout: WIZARD_TIMEOUT,
    },
    basePath: built.basePath,
  };
};

/**
 * The proxy-rewrite for a backend whose API lives under a path: /orders
 * under http://backend/v1 is /v1/orders to it, as the importer reads it.
 */
export const basePathRewrite = (basePath: string) => ({
  regex_uri: ['^(.*)$', `${basePath}$1`],
});

/**
 * The quick page's answers as a draft for the add page, for "Continue in the
 * advanced form".
 *
 * On top of the page's own defaults, since a draft stands in for them: what
 * is not answered yet - no path, no usable address, nothing picked - stays
 * as the page would have started. No methods chosen means every method, and
 * stays so rather than turning into the page's default four.
 */
export const quickRouteToDraft = (q: QuickRoute): RoutePostType => {
  const answered = quickRouteToForm(q);
  const draft: RoutePostType = {
    ...ROUTE_ADD_DEFAULTS,
    ...answered,
    uri: answered.uri || ROUTE_ADD_DEFAULTS.uri,
    methods: answered.methods,
  };
  // A destination picked by id: the page's empty inline upstream is not one
  // to keep beside it.
  if (answered.upstream_id && answered.upstream_id !== UPSTREAM_CUSTOM) delete draft.upstream;
  if (answered.service_id) {
    delete draft.upstream;
    delete draft.upstream_id;
  }
  // The login is asked of the wizard and not yet set: the draft carries no
  // authentication, and enabled it would be saved open to anyone. It starts
  // disabled, for the wizard to enable once the plugin is configured.
  if (q.access?.plugin === 'openid-connect') draft.status = 0;
  return draft;
};

/**
 * What the quick page says is wrong, by field: keys under form.validation, but
 * for `access`, which the clients section shows in its own words.
 */
export type QuickRouteErrors = {
  path?: string;
  name?: string;
  destination?: string;
  /**
   * Only the clients picked, and none picked: a route nobody may call. The
   * clients section says so under its own field.
   */
  access?: string;
  rateLimit?: string;
  /** The Host Override field. */
  overrideHost?: string;
  /** The path the request is rewritten to. */
  overrideUri?: string;
  /** The headers set or taken off. */
  overrideHeaders?: string;
  /** What the wizard's schema refuses that no field of the quick page shows. */
  other?: string[];
};

/**
 * A client id suffix the backend takes (handlers/idp_clients.go): checked
 * here, before a route is posted and deleted again for a refused client.
 */
const CLIENT_ID_SUFFIX = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

const DESTINATION_MISSING = {
  upstream: 'form.validation.upstreamRequired',
  service: 'form.validation.serviceRequired',
} as const;

/**
 * Why the quick page's answers cannot be posted; empty when they can.
 *
 * What is posted is held to the wizard's own schema, so a rule the wizard
 * enforces is one the quick page enforces too. On top of it, what the quick page can
 * say better about its own fields: a path the gateway would never match, and
 * which destination is missing rather than that one is.
 */
export const quickRouteErrors = (q: QuickRoute): QuickRouteErrors => {
  const errors = answerErrors(q);
  const parsed = RoutePostSchema.safeParse(quickRouteToForm(q));
  if (!parsed.success) addSchemaIssues(errors, parsed.error.issues);
  return withoutEmpty(errors);
};

/**
 * What the quick page can say about its own fields better than a schema: a path
 * the gateway would never match, and which destination is missing rather
 * than that one is.
 */
export const answerErrors = (q: QuickRoute): QuickRouteErrors => {
  const errors: QuickRouteErrors = {};
  const path = q.path.trim();
  if (!path) errors.path = 'form.validation.uriRequired';
  else if (!path.startsWith('/')) errors.path = 'form.validation.pathSlash';

  const d = q.destination;
  if (d.kind === 'url') errors.destination = destinationUrlError(d.url);
  else if (d.kind === 'upstream' && !d.upstreamId) errors.destination = DESTINATION_MISSING.upstream;
  else if (d.kind === 'service' && !d.serviceId) errors.destination = DESTINATION_MISSING.service;

  const a = q.access;
  if (a?.plugin === 'openid-connect') {
    const k = a.keycloak;
    if (k.kind === 'create') {
      if (!k.idpId) errors.access = 'form.validation.keycloakConnectionRequired';
      else if (!k.suffix.trim()) errors.access = 'form.validation.keycloakClientIdRequired';
      else if (!CLIENT_ID_SUFFIX.test(k.suffix)) errors.access = 'form.validation.keycloakClientIdInvalid';
    } else if (!k.uuid) {
      errors.access = 'form.validation.keycloakClientRequired';
    }
  } else if (a?.plugin && a.restriction.mode === 'only' && a.restriction.names.length === 0) {
    errors.access = 'form.plugins.clients.accessEmpty';
  }

  const limit = q.rateLimit;
  if (limit && !(Number.isInteger(limit.count) && limit.count >= 1)) {
    errors.rateLimit = 'form.validation.rateLimitCount';
  }

  const o = q.override;
  if (o) {
    const host = o.rewrite.host?.trim();
    if (host && !HOST_NAME.test(host)) errors.overrideHost = 'form.validation.overrideHost';
    // The gateway's own rule for a path the request is rewritten to.
    if (typeof o.rewrite.uri === 'string' && !o.rewrite.uri.startsWith('/')) {
      errors.overrideUri = 'form.validation.pathSlash';
    }
    errors.overrideHeaders = headersError(o);
  }
  return errors;
};

/**
 * What is wrong with the headers set: a name HTTP has no word for, a value
 * with a $, which the gateway reads as a variable and sends changed, a name
 * set twice, case aside - the last one would win - or set and taken off, by
 * the service or here, and a Host header beside a Host Override.
 */
const headersError = (o: QuickOverride): string | undefined => {
  const set = Object.entries(o.rewrite.headers?.set ?? {});
  if (set.some(([name]) => !HEADER_NAME.test(name))) return 'form.validation.headerName';
  if (set.some(([, value]) => value.includes('$'))) return 'form.validation.headerValueDollar';
  // On the rewrite as posted, the service's laid under: a header it takes
  // off undoes one set here - the gateway removes after it sets.
  const merged = (requestRewrite(o) ?? {}) as ProxyRewrite;
  const lower = set.map(([name]) => name.toLowerCase());
  const removed = (merged.headers?.remove ?? []).map((n) => n.toLowerCase());
  const mergedSet = Object.keys(merged.headers?.set ?? {}).map((n) => n.toLowerCase());
  const twice =
    new Set(lower).size < lower.length ||
    lower.some((n) => removed.includes(n)) ||
    (!!merged.host && mergedSet.includes('host'));
  return twice ? 'form.validation.headerTwice' : undefined;
};

/** A schema's refusals, each by the field of the quick page that shows it. */
export const addSchemaIssues = (
  errors: QuickRouteErrors,
  issues: { path: (string | number)[]; message: string }[]
) => {
  for (const issue of issues) {
    const field = issue.path[0];
    if (field === 'uri') errors.path ??= issue.message;
    else if (field === 'name') errors.name ??= issue.message;
    // The destination is told apart by kind, in answerErrors.
    else if (field === 'upstream_id' || field === 'upstream' || field === 'service_id') errors.destination ??= issue.message;
    else (errors.other ??= []).push(issue.message);
  }
};

export const withoutEmpty = (errors: QuickRouteErrors): QuickRouteErrors =>
  Object.fromEntries(Object.entries(errors).filter(([, v]) => v !== undefined)) as QuickRouteErrors;
