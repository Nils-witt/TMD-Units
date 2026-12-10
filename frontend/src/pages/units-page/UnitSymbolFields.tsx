import { MenuItem, Stack, TextField } from '@mui/material';
import {
  einheiten,
  fachaufgaben,
  funktionen,
  grundzeichen,
  organisationen,
  symbole,
  verwaltungsstufen,
} from '@taktische-zeichen/core';
import type { TacticalName, UnitSymbol } from '../../api/types';
import UnitSymbolIcon from '../../components/UnitSymbolIcon';
import { acceptsComponent, cleanSymbol, type SymbolComponent } from '../../lib/unitSymbol';
import './UnitSymbolFields.scss';

interface Option {
  id: string;
  label: string;
  deprecated?: boolean | string;
}

const components: { key: SymbolComponent; label: string; options: Option[] }[] = [
  { key: 'organisation', label: 'Organization', options: organisationen },
  { key: 'fachaufgabe', label: 'Task', options: fachaufgaben },
  { key: 'einheit', label: 'Unit size', options: einheiten },
  { key: 'verwaltungsstufe', label: 'Administrative level', options: verwaltungsstufen },
  { key: 'funktion', label: 'Function', options: funktionen },
  { key: 'symbol', label: 'Symbol', options: symbole },
];

/** Library labels are German; deprecated entries are only kept while selected. */
function OptionSelect({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: string | undefined;
  options: Option[];
  onChange: (value: string | undefined) => void;
}) {
  return (
    <TextField
      select
      size="small"
      label={label}
      value={value ?? ''}
      onChange={(e) => onChange(e.target.value || undefined)}
      className="unit-symbol-fields__select"
    >
      <MenuItem value="">
        <em>None</em>
      </MenuItem>
      {options
        .filter((o) => !o.deprecated || o.id === value)
        .map((o) => (
          <MenuItem key={o.id} value={o.id}>
            {o.label}
          </MenuItem>
        ))}
    </TextField>
  );
}

export default function UnitSymbolFields({
  value,
  onChange,
  tacticalName,
}: {
  value: UnitSymbol;
  onChange: (value: UnitSymbol) => void;
  tacticalName: TacticalName | null;
}) {
  const set = (key: keyof UnitSymbol, v: string | undefined) => onChange({ ...value, [key]: v });
  return (
    <Stack direction="row" spacing={2} useFlexGap className="unit-symbol-fields">
      <UnitSymbolIcon symbol={cleanSymbol(value)} tacticalName={tacticalName} size="large" />
      <Stack direction="row" spacing={2} useFlexGap className="unit-symbol-fields__selects">
        <OptionSelect
          label="Base symbol"
          value={value.grundzeichen}
          options={grundzeichen}
          onChange={(v) => set('grundzeichen', v)}
        />
        {components
          .filter(({ key }) => acceptsComponent(value.grundzeichen, key))
          .map(({ key, label, options }) => (
            <OptionSelect
              key={key}
              label={label}
              value={value[key]}
              options={options}
              onChange={(v) => set(key, v)}
            />
          ))}
      </Stack>
    </Stack>
  );
}
