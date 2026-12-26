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
import { notifications } from '@mantine/notifications';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { AxiosError, type InternalAxiosRequestConfig } from 'axios';
import { getDefaultStore } from 'jotai';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { User } from '@/apis/auth';
import { type InstanceGrouping, instanceGroupingApi } from '@/apis/instance-grouping';
import { type Instance, instanceApi } from '@/apis/instances';
import { currentUserAtom } from '@/stores/auth';

import { InstanceGroupingTab } from './InstanceGroupingTab';

vi.mock('react-i18next', async (original) => {
  const t = (key: string, data?: Record<string, unknown>) =>
    data ? `${key} ${Object.values(data).join(' ')}` : key;
  return {
    ...(await original<typeof import('react-i18next')>()),
    useTranslation: () => ({ t }),
  };
});
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));

const G = 'settings.grouping';
const stored: InstanceGrouping = {
  mode: 'department',
  departments: [
    { id: 'd1', name: 'Payments', default: true },
    { id: 'd2', name: 'Retail' },
  ],
  regions: [{ id: 'r1', name: 'Europe', default: true }],
  revision: 4,
};
const instances = [
  { id: 'i1', name: 'cluster-a', department_id: 'd1', region_id: 'r1' },
  { id: 'i2', name: 'cluster-b', department_id: 'd1' },
] as Instance[];

const refused = (status: number, data: object) => {
  const config = {} as InternalAxiosRequestConfig;
  return new AxiosError('refused', undefined, config, null, {
    status,
    statusText: '',
    headers: {},
    config,
    data,
  });
};

const get = vi.spyOn(instanceGroupingApi, 'get');
const update = vi.spyOn(instanceGroupingApi, 'update');
const list = vi.spyOn(instanceApi, 'list');

const show = async () => {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MantineProvider env="test">
        <InstanceGroupingTab />
      </MantineProvider>
    </QueryClientProvider>
  );
  await screen.findByRole('radio', { name: `${G}.byDepartment` });
};

const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }));
const names = (mode: 'department' | 'region' = 'department') =>
  screen
    .queryAllByRole<HTMLInputElement>('textbox', { name: `${G}.${mode}.name` })
    .map((input) => input.value);
const rename = (index: number, value: string) =>
  fireEvent.change(screen.getAllByRole('textbox')[index], { target: { value } });
const save = () => press('form.btn.save');

beforeEach(() => {
  vi.resetAllMocks();
  getDefaultStore().set(currentUserAtom, { id: 'u1', username: 'admin' } as User);
  get.mockResolvedValue(stored);
  list.mockResolvedValue(instances);
  update.mockImplementation(async (sent) => ({ ...sent, revision: sent.revision + 1 }));
});
afterEach(() => {
  cleanup();
  getDefaultStore().set(currentUserAtom, null);
});

describe('the grouping of the clusters', () => {
  it('shows the groups of the mode, with how many instances each has', async () => {
    await show();

    expect(names()).toEqual(['Payments', 'Retail']);
    expect(await screen.findByText(`${G}.instances 2`)).toBeInTheDocument();
    expect(screen.getByText(`${G}.instances 0`)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: `${G}.makeDefault Payments` })).toHaveAttribute(
      'aria-pressed',
      'true'
    );
    // Nothing to save yet.
    expect(screen.getByRole('button', { name: 'form.btn.save' })).toBeDisabled();
  });

  it('saves the groups renamed, ordered and added, and the default one', async () => {
    await show();
    rename(1, ' Shops ');
    press(`${G}.moveUp Shops`);
    press(`${G}.department.add`);
    rename(2, 'Logistics');
    press(`${G}.makeDefault Logistics`);
    save();

    await waitFor(() => expect(update).toHaveBeenCalled());
    expect(update.mock.calls[0][0]).toEqual({
      ...stored,
      departments: [
        { id: 'd2', name: 'Shops', default: false },
        { id: 'd1', name: 'Payments', default: false },
        { id: '', name: 'Logistics', default: true },
      ],
    });
    // What was saved is what is shown: there is nothing left to save.
    await waitFor(() => expect(screen.getByRole('button', { name: 'form.btn.save' })).toBeDisabled());
    expect(names()).toEqual(['Shops', 'Payments', 'Logistics']);
  });

  it('makes the first group the default, and the next one when it is deleted', async () => {
    get.mockResolvedValue({ ...stored, departments: [] });
    list.mockResolvedValue([]);
    await show();
    press(`${G}.department.add`);
    rename(0, 'One');
    press(`${G}.department.add`);
    rename(1, 'Two');
    const isDefault = (name: string) =>
      screen.getByRole('button', { name: `${G}.makeDefault ${name}` }).getAttribute('aria-pressed');
    expect([isDefault('One'), isDefault('Two')]).toEqual(['true', 'false']);

    press(`${G}.remove One`);
    expect(names()).toEqual(['Two']);
    expect(isDefault('Two')).toBe('true');
  });

  it('names the instances of a group that cannot be deleted, and keeps it', async () => {
    await show();
    await screen.findByText(`${G}.instances 2`);
    press(`${G}.remove Payments`);

    expect(
      screen.getByText(`${G}.department.inUse Payments cluster-a, cluster-b`)
    ).toBeInTheDocument();
    expect(names()).toEqual(['Payments', 'Retail']);
    expect(screen.getByRole('button', { name: 'form.btn.save' })).toBeDisabled();

    // One with none in it goes.
    press(`${G}.remove Retail`);
    expect(names()).toEqual(['Payments']);
  });

  it('reads the instances again when a group is held, and lets it go once they have left', async () => {
    await show();
    await screen.findByText(`${G}.instances 2`);
    list.mockResolvedValue([]);
    press(`${G}.remove Payments`);
    expect(screen.getByText(/department\.inUse/)).toBeInTheDocument();

    await waitFor(() => expect(list).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByText(/department\.inUse/)).toBeNull());
    press(`${G}.remove Payments`);
    expect(names()).toEqual(['Retail']);
  });

  it('says that the instances could not be read, as their number is then missing', async () => {
    // A 4xx is not retried by itself.
    list.mockRejectedValue(refused(403, { error: 'no' }));
    await show();
    expect(await screen.findByText(`${G}.instancesUnread`)).toBeInTheDocument();
    expect(names()).toEqual(['Payments', 'Retail']);
  });

  it('keeps both lists when the mode changes, and says who has no group in the new one', async () => {
    await show();
    await screen.findByText(`${G}.instances 2`);
    fireEvent.click(screen.getByRole('radio', { name: `${G}.byRegion` }));

    expect(names('region')).toEqual(['Europe']);
    expect(screen.getByText(`${G}.region.unassigned 1`)).toBeInTheDocument();
    save();
    await waitFor(() => expect(update).toHaveBeenCalled());
    expect(update.mock.calls[0][0]).toMatchObject({
      mode: 'region',
      departments: [{ id: 'd1' }, { id: 'd2' }],
      regions: [{ id: 'r1' }],
    });
  });

  it('keeps what was saved when a read sent before the save answers after it', async () => {
    await show();
    rename(1, 'Shops');
    let answer: (read: InstanceGrouping) => void = () => {};
    get.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
    fireEvent(window, new Event('visibilitychange'));
    await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
    save();
    await waitFor(() => expect(notifications.show).toHaveBeenCalled());

    await act(async () => {
      answer(stored);
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    expect(names()).toEqual(['Payments', 'Shops']);
    // The next change is made on what was saved, so it is not refused.
    rename(0, 'Billing');
    save();
    await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
    expect(update.mock.calls[1][0].revision).toBe(5);
  });

  it('says why the groups were refused, and keeps what was typed', async () => {
    update.mockRejectedValue(
      refused(422, { code: 'group_name_duplicate', mode: 'department', name: 'Payments' })
    );
    await show();
    rename(1, 'payments');
    save();

    expect(await screen.findByText(`${G}.department.nameDuplicate Payments`)).toBeInTheDocument();
    expect(names()).toEqual(['Payments', 'payments']);

    // Corrected, it is said no more; given up, what was read is back.
    rename(1, 'Retail 2');
    expect(screen.queryByText(/nameDuplicate/)).toBeNull();
    press(`${G}.discard`);
    expect(names()).toEqual(['Payments', 'Retail']);
  });

  it('offers to reload when someone else saved in the meantime', async () => {
    update.mockRejectedValue(refused(409, { code: 'grouping_changed' }));
    await show();
    rename(1, 'Shops');
    get.mockResolvedValue({
      ...stored,
      departments: [{ id: 'd9', name: 'Theirs', default: true }],
      revision: 5,
    });
    save();

    expect(await screen.findByText(`${G}.changed`)).toBeInTheDocument();
    expect(names()).toEqual(['Payments', 'Shops']);
    expect(screen.getByRole('button', { name: 'form.btn.save' })).toBeDisabled();

    press(`${G}.reload`);
    await waitFor(() => expect(names()).toEqual(['Theirs']));
    expect(screen.queryByText(`${G}.changed`)).toBeNull();
  });

  it('says that the reload failed, and keeps what was typed until one succeeds', async () => {
    update.mockRejectedValue(refused(409, { code: 'grouping_changed' }));
    await show();
    rename(1, 'Shops');
    save();
    await screen.findByText(`${G}.changed`);
    expect(screen.queryByText(`${G}.loadFailed`)).toBeNull();

    // A 4xx is not retried by itself.
    get.mockRejectedValueOnce(refused(403, { error: 'no' }));
    press(`${G}.reload`);
    expect(await screen.findByText(`${G}.loadFailed`)).toBeInTheDocument();
    expect(screen.getByText(`${G}.changed`)).toBeInTheDocument();
    expect(names()).toEqual(['Payments', 'Shops']);

    press(`${G}.reload`);
    await waitFor(() => expect(names()).toEqual(['Payments', 'Retail']));
    expect(screen.queryByText(`${G}.loadFailed`)).toBeNull();
  });
});

it('says that the groups could not be read, and reads them again', async () => {
  // A 4xx is not retried by itself.
  get.mockRejectedValueOnce(refused(403, { error: 'no' }));
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MantineProvider env="test">
        <InstanceGroupingTab />
      </MantineProvider>
    </QueryClientProvider>
  );
  expect(await screen.findByText(`${G}.loadFailed`)).toBeInTheDocument();

  press(`${G}.reload`);
  expect(await screen.findByRole('radio', { name: `${G}.byRegion` })).toBeInTheDocument();
});
