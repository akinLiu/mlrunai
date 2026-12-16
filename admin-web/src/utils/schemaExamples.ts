// Starter examples for the `param_schema` JSON editor in the version dialog.

const IMAGE_EXAMPLE = [
  {
    key: 'size',
    label: 'Size',
    type: 'select',
    required: true,
    default: '1024x1024',
    options: ['1024x1024', '1024x1792', '1792x1024'],
  },
  {
    key: 'count',
    label: 'Image Count',
    type: 'select',
    required: true,
    default: '1',
    options: ['1', '2'],
  },
]

const VIDEO_EXAMPLE = [
  {
    key: 'aspect_ratio',
    label: 'Aspect Ratio',
    type: 'select',
    required: true,
    default: '16:9',
    options: ['16:9', '9:16', '1:1'],
  },
  {
    key: 'duration',
    label: 'Duration (s)',
    type: 'select',
    required: true,
    default: '5',
    options: ['5', '10'],
  },
  {
    key: 'resolution',
    label: 'Resolution',
    type: 'select',
    required: true,
    default: '720p',
    options: ['720p', '1080p'],
  },
]

export const PARAM_SCHEMA_EXAMPLE_IMAGE = JSON.stringify(IMAGE_EXAMPLE, null, 2)
export const PARAM_SCHEMA_EXAMPLE_VIDEO = JSON.stringify(VIDEO_EXAMPLE, null, 2)

export const PARAM_SCHEMA_HINT =
  'Must be a JSON array of objects: {key, label, type, required?, default?, options?, min?, max?}. ' +
  'type is one of select | number | boolean | text; select requires a non-empty options array; keys must be unique.'

export const CAPABILITIES_HINT =
  'Optional JSON object describing the version, e.g. {"text_to_image": true, "image_to_image": false}. Must be a JSON object.'

export function defaultParamSchemaExample(modality: string | null | undefined): string {
  return modality === 'video' ? PARAM_SCHEMA_EXAMPLE_VIDEO : PARAM_SCHEMA_EXAMPLE_IMAGE
}
