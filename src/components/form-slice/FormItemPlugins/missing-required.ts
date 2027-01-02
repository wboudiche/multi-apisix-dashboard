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

type RequiredSchema = {
  required?: string[];
  properties?: Record<string, { default?: unknown; [k: string]: unknown }>;
};

/**
 * The fields a plugin's schema requires that the form leaves empty, in the
 * schema's order. One with a default is not missing: the gateway fills it in.
 * Only the top level: what nests deeper, and every other rule, is the
 * gateway's to check on save, as before (#487).
 */
export const missingRequired = (
  schema: RequiredSchema | undefined,
  value: Record<string, unknown>
): string[] =>
  (schema?.required ?? []).filter((key) => {
    if (schema?.properties?.[key]?.default !== undefined) return false;
    const v = value[key];
    return v === undefined || v === null || (typeof v === 'string' && v.trim() === '');
  });
