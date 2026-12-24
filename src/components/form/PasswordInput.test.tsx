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
import { cleanup, render, screen } from '@testing-library/react';
import { useForm } from 'react-hook-form';
import { afterEach, describe, expect, it } from 'vitest';

import { FormItemPasswordInput } from './PasswordInput';

const label = 'token';

const Field = ({ autoComplete }: { autoComplete?: string }) => {
  const { control } = useForm<{ token: string }>({ defaultValues: { token: '' } });
  return (
    <MantineProvider env="test">
      <FormItemPasswordInput
        control={control}
        name="token"
        label={label}
        autoComplete={autoComplete}
      />
    </MantineProvider>
  );
};

afterEach(cleanup);

describe('FormItemPasswordInput', () => {
  it('keeps the password saved for the dashboard out of the secret', () => {
    render(<Field />);
    expect(screen.getByLabelText(label)).toHaveAttribute('autocomplete', 'new-password');
  });

  it('lets a form ask for something else', () => {
    render(<Field autoComplete="off" />);
    expect(screen.getByLabelText(label)).toHaveAttribute('autocomplete', 'off');
  });
});
