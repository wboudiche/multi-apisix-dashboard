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
import { MantineProvider } from '@mantine/core';
import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { AddressText } from './AddressText';

/** The address as rendered, with a bar where it may go to a new line. */
const joints = (address: string) => {
  const { container } = render(
    <MantineProvider>
      <AddressText address={address} />
    </MantineProvider>
  );
  const text = container.querySelector('p')!;
  // What a reader copies is the address, nothing added to it.
  expect(text.textContent).toBe(address);
  return text.innerHTML.replaceAll('<wbr>', '|');
};

describe('AddressText', () => {
  it('cuts a Kubernetes name after its dashes and its dots', () => {
    expect(joints('http://apisix-cp-admin.apisix-dashboard.svc.cluster.local:9180')).toBe(
      'http://|apisix-|cp-|admin.|apisix-|dashboard.|svc.|cluster.|local:9180'
    );
  });

  it('never cuts inside an IP address or before its port', () => {
    expect(joints('http://127.0.0.1:19180')).toBe('http://|127.0.0.1:19180');
  });

  it('shows an address it finds no joint in', () => {
    expect(joints('localhost')).toBe('localhost');
  });
});
