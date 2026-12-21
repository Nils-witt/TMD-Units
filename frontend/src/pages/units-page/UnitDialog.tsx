import { type FormEvent, useState } from 'react';
import {
  Autocomplete,
  Button,
  FormControlLabel,
  Stack,
  Switch,
  TextField,
  Typography,
} from '@mui/material';
import type { GroupRef, PositionInput, Unit, UnitInput } from '../../api/types';
import ErrorBanner from '../../components/ErrorBanner';
import Modal from '../../components/Modal';
import { useAuth } from '../../hooks/useAuth';
import { useGroups } from '../../hooks/useGroups';
import { errorMessage } from '../../lib/errors';
import { KMH_PER_MS } from '../../lib/format';
import { cleanTacticalName } from '../../lib/tacticalName';
import {
  attributeDraftErrors,
  attributesFromDrafts,
  toAttributeDrafts,
} from '../../lib/unitAttributes';
import { cleanSymbol } from '../../lib/unitSymbol';
import TacticalNameFields from './TacticalNameFields';
import UnitAttributesFields from './UnitAttributesFields';
import UnitSymbolFields from './UnitSymbolFields';
import './UnitDialog.scss';

/** Parses a decimal typed with either "." or "," as separator; NaN if it isn't one. */
function parseDecimal(value: string): number {
  const v = value.trim().replace(',', '.');
  return v === '' ? NaN : Number(v);
}

function inRange(value: number, limit: number): boolean {
  return Number.isFinite(value) && value >= -limit && value <= limit;
}

/** What the dialog submits. The position is set through its own endpoint, so
 * it is separate from the unit's fields: undefined leaves it unchanged, null
 * clears it. */
export interface UnitSubmission {
  unit: UnitInput;
  position?: PositionInput | null;
}

/** Mounted by the modal only while it is open, so it starts fresh each time. */
function UnitForm({
  unit,
  onClose,
  onSubmit,
}: {
  unit: Unit | null;
  onClose: () => void;
  onSubmit: (submission: UnitSubmission) => Promise<void>;
}) {
  // Only administrators may list groups and assign units to them.
  const isAdmin = useAuth().user?.isAdmin ?? false;
  const { groups: allGroups, loading: groupsLoading } = useGroups(isAdmin);
  const editing = unit != null;
  const initial = unit?.position;
  const [name, setName] = useState(unit?.name ?? '');
  const [hasPosition, setHasPosition] = useState(initial != null);
  const [lat, setLat] = useState(initial ? String(initial.lat) : '');
  const [lon, setLon] = useState(initial ? String(initial.lon) : '');
  const [height, setHeight] = useState(initial?.height != null ? String(initial.height) : '');
  // A position entered by hand is exact, so a new one starts at 0 m; an
  // existing one keeps what it was measured with.
  const [accuracy, setAccuracy] = useState(
    initial == null ? '0' : initial.accuracy != null ? String(initial.accuracy) : '',
  );
  // Speed is edited in km/h; an untouched field keeps the exact m/s value.
  const initialSpeed =
    initial?.speed != null ? String(Number((initial.speed * KMH_PER_MS).toFixed(1))) : '';
  const [speed, setSpeed] = useState(initialSpeed);
  const [course, setCourse] = useState(initial?.course != null ? String(initial.course) : '');
  const [symbol, setSymbol] = useState(unit?.symbol ?? {});
  const [tacticalName, setTacticalName] = useState(unit?.tacticalName ?? {});
  const [attributes, setAttributes] = useState(() => toAttributeDrafts(unit?.attributes ?? []));
  const attributeErrors = attributeDraftErrors(attributes);
  const attributesInvalid = attributeErrors.some((e) => e.key != null || e.value != null);
  const [groups, setGroups] = useState<GroupRef[]>(unit?.groups ?? []);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const latValue = parseDecimal(lat);
  const lonValue = parseDecimal(lon);
  const heightValue = height.trim() === '' ? null : parseDecimal(height);
  const latInvalid = hasPosition && lat.trim() !== '' && !inRange(latValue, 90);
  const lonInvalid = hasPosition && lon.trim() !== '' && !inRange(lonValue, 180);
  const heightInvalid = hasPosition && heightValue !== null && !Number.isFinite(heightValue);
  const accuracyValue = accuracy.trim() === '' ? null : parseDecimal(accuracy);
  const accuracyInvalid =
    hasPosition &&
    accuracyValue !== null &&
    !(Number.isFinite(accuracyValue) && accuracyValue >= 0);
  const speedKmh = speed.trim() === '' ? null : parseDecimal(speed);
  const speedInvalid =
    hasPosition && speedKmh !== null && !(Number.isFinite(speedKmh) && speedKmh >= 0);
  const speedValue =
    speed === initialSpeed
      ? (initial?.speed ?? null)
      : speedKmh === null
        ? null
        : speedKmh / KMH_PER_MS;
  const courseValue = course.trim() === '' ? null : parseDecimal(course);
  const courseInvalid =
    hasPosition &&
    courseValue !== null &&
    !(Number.isFinite(courseValue) && courseValue >= 0 && courseValue < 360);
  const positionIncomplete =
    hasPosition &&
    (!inRange(latValue, 90) ||
      !inRange(lonValue, 180) ||
      heightInvalid ||
      accuracyInvalid ||
      speedInvalid ||
      courseInvalid);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    // An unchanged position isn't sent, so it keeps when it was measured; a
    // new one is stamped with the current time by the server.
    let position: UnitSubmission['position'];
    if (hasPosition) {
      const unchanged =
        initial != null &&
        initial.lat === latValue &&
        initial.lon === lonValue &&
        initial.height === heightValue &&
        initial.accuracy === accuracyValue &&
        initial.speed === speedValue &&
        initial.course === courseValue;
      if (!unchanged) {
        position = {
          lat: latValue,
          lon: lonValue,
          height: heightValue,
          accuracy: accuracyValue,
          speed: speedValue,
          course: courseValue,
        };
      }
    } else if (initial != null) {
      position = null;
    }
    try {
      await onSubmit({
        unit: {
          name: name.trim(),
          symbol: cleanSymbol(symbol),
          tacticalName: cleanTacticalName(tacticalName),
          attributes: attributesFromDrafts(attributes),
          ...(isAdmin ? { groupIds: groups.map((g) => g.id) } : {}),
        },
        position,
      });
      onClose();
    } catch (err) {
      setError(errorMessage(err));
      setSubmitting(false);
    }
  };

  return (
    <Stack component="form" spacing={3} className="unit-dialog__form" onSubmit={handleSubmit}>
      <ErrorBanner message={error} />
      <TextField
        label="Name"
        size="small"
        required
        autoFocus
        value={name}
        onChange={(e) => setName(e.target.value)}
      />
      <Stack spacing={1.5}>
        <Typography variant="subtitle2">Tactical name</Typography>
        <TacticalNameFields value={tacticalName} onChange={setTacticalName} />
      </Stack>
      <Stack spacing={1.5}>
        <Typography variant="subtitle2">Tactical symbol</Typography>
        <UnitSymbolFields value={symbol} tacticalName={tacticalName} onChange={setSymbol} />
      </Stack>
      <Stack spacing={1.5}>
        <Typography variant="subtitle2">Attributes</Typography>
        <UnitAttributesFields
          value={attributes}
          errors={attributeErrors}
          onChange={setAttributes}
        />
      </Stack>
      {isAdmin && (
        <Autocomplete
          multiple
          size="small"
          options={allGroups.map((g): GroupRef => ({ id: g.id, name: g.name }))}
          loading={groupsLoading}
          value={groups}
          onChange={(_, value) => setGroups(value)}
          getOptionLabel={(g) => g.name}
          isOptionEqualToValue={(a, b) => a.id === b.id}
          noOptionsText="No groups"
          renderInput={(params) => (
            <TextField {...params} label="Groups" helperText="Groups the unit is assigned to" />
          )}
        />
      )}
      <FormControlLabel
        control={
          <Switch checked={hasPosition} onChange={(e) => setHasPosition(e.target.checked)} />
        }
        label="Position known"
      />
      {hasPosition && (
        <Stack direction="row" spacing={2} useFlexGap className="unit-dialog__coordinates">
          <TextField
            label="Latitude"
            size="small"
            required
            slotProps={{ htmlInput: { inputMode: 'decimal' } }}
            error={latInvalid}
            helperText="−90 to 90°"
            value={lat}
            onChange={(e) => setLat(e.target.value)}
          />
          <TextField
            label="Longitude"
            size="small"
            required
            slotProps={{ htmlInput: { inputMode: 'decimal' } }}
            error={lonInvalid}
            helperText="−180 to 180°"
            value={lon}
            onChange={(e) => setLon(e.target.value)}
          />
          <TextField
            label="Height"
            size="small"
            slotProps={{ htmlInput: { inputMode: 'decimal' } }}
            error={heightInvalid}
            helperText="Meters, optional"
            value={height}
            onChange={(e) => setHeight(e.target.value)}
          />
          <TextField
            label="Accuracy"
            size="small"
            slotProps={{ htmlInput: { inputMode: 'decimal' } }}
            error={accuracyInvalid}
            helperText="Meters, optional"
            value={accuracy}
            onChange={(e) => setAccuracy(e.target.value)}
          />
          <TextField
            label="Speed"
            size="small"
            slotProps={{ htmlInput: { inputMode: 'decimal' } }}
            error={speedInvalid}
            helperText="km/h, optional"
            value={speed}
            onChange={(e) => setSpeed(e.target.value)}
          />
          <TextField
            label="Course"
            size="small"
            slotProps={{ htmlInput: { inputMode: 'decimal' } }}
            error={courseInvalid}
            helperText="Degrees from north, optional"
            value={course}
            onChange={(e) => setCourse(e.target.value)}
          />
        </Stack>
      )}
      <Stack direction="row" spacing={1} className="unit-dialog__actions">
        <Button onClick={onClose} disabled={submitting}>
          Cancel
        </Button>
        <Button
          type="submit"
          variant="contained"
          disabled={submitting || !name.trim() || positionIncomplete || attributesInvalid}
        >
          {editing ? 'Save' : 'Create'}
        </Button>
      </Stack>
    </Stack>
  );
}

/** Creates a unit (`unit` is null) or edits an existing one. */
export default function UnitDialog({
  open,
  unit,
  onClose,
  onSubmit,
}: {
  open: boolean;
  unit: Unit | null;
  onClose: () => void;
  onSubmit: (submission: UnitSubmission) => Promise<void>;
}) {
  return (
    <Modal open={open} title={unit ? `Edit ${unit.name}` : 'New unit'} onClose={onClose}>
      <UnitForm unit={unit} onClose={onClose} onSubmit={onSubmit} />
    </Modal>
  );
}
