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
import { Stack } from '@mantine/core';
import { useFormContext, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';

import { FormItemSwitch } from '@/components/form/Switch';
import { FormItemTextInput } from '@/components/form/TextInput';

import type { RoutePostType } from './schema';

/**
 * Under a route's custom upstream: "also save it as a reusable upstream"
 * (#478). Written into the route, the upstream is the route's alone and is
 * not listed under Upstreams; ticked, it is created there and the route
 * refers to it (reusable-upstream.ts).
 */
export const ReusableUpstreamOption = () => {
  const { t } = useTranslation();
  const { control } = useFormContext<RoutePostType>();
  const on = useWatch({ control, name: '__save_upstream' });
  const routeName = useWatch({ control, name: 'name' });
  return (
    <Stack gap="xs" mt="sm">
      <FormItemSwitch
        control={control}
        name="__save_upstream"
        label={t('form.upstreams.saveReusable')}
        description={t('form.upstreams.saveReusableDesc')}
        labelPosition="right"
      />
      {on && (
        <FormItemTextInput
          control={control}
          name="__save_upstream_name"
          label={t('form.upstreams.saveReusableName')}
          description={t('form.upstreams.saveReusableNameDesc')}
          placeholder={routeName}
        />
      )}
    </Stack>
  );
};
