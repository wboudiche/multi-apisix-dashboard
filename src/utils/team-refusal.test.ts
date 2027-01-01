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

  it('says a reference to another team’s resource in the reader’s language', () => {
    const error = {
      response: { data: { code: 'reference_other_team', error_msg: 'raw text' } },
    };
    expect(proxyFailureText(error)).toBe(i18n.t('error.referenceOtherTeam'));
    expect(proxyFailureText(error)).not.toBe('error.referenceOtherTeam');
  });

  it('gives the gateway’s own message otherwise', () => {
    expect(proxyFailureText({ response: { data: { error_msg: 'invalid route' } } })).toBe(
      'invalid route'
    );
  });
});
