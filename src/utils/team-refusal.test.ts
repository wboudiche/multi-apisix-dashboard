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
import { describe, expect, it } from 'vitest';

import i18n from '@/config/i18n';

import { proxyFailureText } from './team-refusal';

describe('proxyFailureText', () => {
  it('says that a write may have been saved, whatever the backend wrote', () => {
    const error = {
      response: { data: { code: 'write_outcome_unknown', error_msg: 'raw text' } },
    };
    expect(proxyFailureText(error)).toBe(i18n.t('error.writeOutcomeUnknown'));
    expect(proxyFailureText(error)).not.toBe('error.writeOutcomeUnknown');
  });

  it('says in the reader\'s language that code is an admin\'s to set', () => {
    const error = {
      response: { data: { code: 'code_admin_only', error_msg: 'Only an admin of the instance' } },
    };
    expect(proxyFailureText(error)).toBe(i18n.t('error.codeAdminOnly'));
    expect(proxyFailureText(error)).not.toBe('error.codeAdminOnly');
  });

  it('gives the gateway’s own message otherwise', () => {
    expect(proxyFailureText({ response: { data: { error_msg: 'invalid route' } } })).toBe(
      'invalid route'
    );
  });
});
