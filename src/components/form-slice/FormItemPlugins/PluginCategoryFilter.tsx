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
import { Chip, Group } from '@mantine/core';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import { categoriesOf, CATEGORY_COLORS, type PluginCategory } from './pluginMetadata';

const ALL = 'all';

export type PluginCategoryFilterProps = {
  plugins: string[];
  value: PluginCategory | null;
  onChange: (category: PluginCategory | null) => void;
};

/**
 * Shows one category of plugins at a time (#480): "All", then each category
 * the plugins fall in, with how many. Nothing to choose from when they are
 * all of one category, so nothing is shown then.
 */
export const PluginCategoryFilter = (props: PluginCategoryFilterProps) => {
  const { plugins, value, onChange } = props;
  const { t } = useTranslation();
  const categories = useMemo(() => categoriesOf(plugins), [plugins]);
  if (categories.length < 2) return null;
  // A category with no plugin left is no filter (inCategory): say "All".
  const current = value && categories.some((c) => c.category === value) ? value : ALL;
  return (
    <Chip.Group
      multiple={false}
      value={current}
      onChange={(v) => onChange(v === ALL ? null : (v as PluginCategory))}
    >
      <Group gap={6} role="radiogroup" aria-label={t('form.plugins.filterByCategory')}>
        <Chip value={ALL} size="xs" variant="light">
          {t('form.plugins.allCategories', { total: plugins.length })}
        </Chip>
        {categories.map(({ category, count }) => (
          <Chip
            key={category}
            value={category}
            size="xs"
            variant="light"
            color={CATEGORY_COLORS[category]}
          >
            {/* eslint-disable-next-line local/readable-key -- one key per plugin category */}
            {t(`form.plugins.category.${category}`)} ({count})
          </Chip>
        ))}
      </Group>
    </Chip.Group>
  );
};
