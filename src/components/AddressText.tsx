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
import { Text } from '@mantine/core';
import { Fragment } from 'react';

/**
 * Where an address may go to a new line: after `//`, after a dash, after a dot
 * that a letter follows. Never inside an IP address, which then reads as two
 * numbers.
 */
const PART = /.+?(?:\/\/|-|\.(?=[a-z])|$)/gi;

/**
 * An address in a table cell, cut at its natural joints when room runs short.
 * A Kubernetes name (`apisix-cp-admin.apisix-dashboard.svc.cluster.local`) cut
 * at its dashes alone kept the column so wide that the table passed the screen,
 * and the sticky actions column then covered the ones before it.
 */
export const AddressText = ({ address }: { address: string }) => (
  <Text size="sm" ff="monospace" c="dimmed">
    {(address.match(PART) ?? []).map((part, i) => (
      <Fragment key={i}>
        {i > 0 && <wbr />}
        {part}
      </Fragment>
    ))}
  </Text>
);
