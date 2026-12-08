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

import {
  Alert,
  Badge,
  Box,
  Button,
  Group,
  NumberInput,
  Paper,
  Select,
  Stack,
  Text,
  TextInput,
} from '@mantine/core';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { NodeDns } from '@/apis/instances';
import { nodeApi, type ResolvedNodes } from '@/apis/nodes';
import { clusterReasonLabel } from '@/config/cluster-reason';
import { describeError } from '@/utils/api-error';

const SCHEMES: NodeDns['node_dns_scheme'][] = ['http', 'https'];

type Props = {
  value: NodeDns;
  onChange: (value: NodeDns) => void;
  /** What is wrong with the name. */
  error?: string | null;
  /** Says whether the name can be tried, and shows why not. */
  validate: () => boolean;
};

/** What a name was found to give. */
const Resolved = ({ result }: { result: ResolvedNodes }) => {
  const { t } = useTranslation();
  if (result.problem) {
    return (
      <Alert color="red" variant="light" role="alert">
        <Text size="sm">
          {clusterReasonLabel(t, result.problem) ?? t('instances.resolveFailed')}
        </Text>
        {result.detail && (
          <Text size="xs" c="dimmed">
            {result.detail}
          </Text>
        )}
      </Alert>
    );
  }
  return (
    <Stack gap="xs">
      {result.nodes.length === 1 && (
        <Alert color="orange" variant="light" role="alert">
          {t('instances.resolvedOne')}
        </Alert>
      )}
      <Box mah={180} style={{ overflowY: 'auto' }} data-testid="resolved-nodes">
        {result.nodes.map((node) => (
          <Box key={node.address} py={2}>
            <Group gap="sm" wrap="nowrap">
              <Text size="sm" ff="monospace">
                {node.address}
              </Text>
              <Badge color={node.reachable ? 'green' : 'red'} variant="light">
                {node.reachable ? t('instances.resolvedAnswers') : t('instances.resolvedSilent')}
              </Badge>
            </Group>
            {node.error && (
              <Text size="xs" c="dimmed">
                {node.error}
              </Text>
            )}
          </Box>
        ))}
      </Box>
      {result.left_out > 0 && (
        <Text size="sm" c="orange">
          {t('nodes.leftOut', { left: result.left_out })}
        </Text>
      )}
    </Stack>
  );
};

/** The DNS name the nodes of a cluster are found from (clusters spec §5.1). */
export const NodeDnsFields = ({ value, onChange, error, validate }: Props) => {
  const { t } = useTranslation();
  const [resolving, setResolving] = useState(false);
  const [result, setResult] = useState<ResolvedNodes | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  // Which version of the fields is shown: an answer about another is dropped.
  const version = useRef(0);

  const forget = () => {
    version.current += 1;
    setResolving(false);
    setResult(null);
    setFailure(null);
  };

  const edit = (change: Partial<NodeDns>) => {
    forget();
    onChange({ ...value, ...change });
  };

  const resolve = async () => {
    forget();
    if (!validate()) return;
    const asked = version.current;
    setResolving(true);
    try {
      const answer = await nodeApi.resolve({ ...value, node_dns: value.node_dns.trim() });
      if (version.current === asked) setResult(answer);
    } catch (e) {
      if (version.current === asked) setFailure(describeError(e, t('instances.resolveFailed')));
    } finally {
      if (version.current === asked) setResolving(false);
    }
  };

  return (
    <Paper p="md" withBorder role="group" aria-label={t('instances.nodesByDns')}>
      <Stack gap="md">
        <TextInput
          label={t('instances.nodeDns')}
          description={t('instances.nodeDnsHint')}
          /* eslint-disable-next-line i18next/no-literal-string -- an example name, not prose */
          placeholder="apisix-dp-control.apisix.svc.cluster.local:9090"
          required
          value={value.node_dns}
          error={error}
          onChange={(e) => edit({ node_dns: e.target.value })}
        />
        <Group grow align="flex-start">
          <Select
            label={t('instances.nodeDnsScheme')}
            description={t('instances.nodeDnsSchemeHint')}
            allowDeselect={false}
            data={SCHEMES}
            value={value.node_dns_scheme}
            onChange={(scheme) => edit({ node_dns_scheme: scheme === 'https' ? 'https' : 'http' })}
          />
          <NumberInput
            label={t('instances.nodeDnsGatewayPort')}
            description={t('instances.nodeDnsGatewayPortHint')}
             
            placeholder="9080"
            min={1}
            max={65535}
            allowDecimal={false}
            allowNegative={false}
            clampBehavior="strict"
            hideControls
            value={value.node_dns_gateway_port || ''}
            onChange={(port) => edit({ node_dns_gateway_port: Number(port) })}
          />
        </Group>
        <Group>
          <Button variant="light" size="sm" loading={resolving} onClick={resolve}>
            {t('instances.resolve')}
          </Button>
        </Group>
        {failure && (
          <Alert color="red" variant="light" role="alert">
            {failure}
          </Alert>
        )}
        {result && <Resolved result={result} />}
      </Stack>
    </Paper>
  );
};
