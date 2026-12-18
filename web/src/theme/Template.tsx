import { createElement, useMemo } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { Icon } from '../components/icons'
import type { IconName } from '../components/icons'

// Декларативный рендер шаблонов темы. Никакого исполняемого кода из темы:
// только HTML с data-атрибутами, привязка к данным и разрешённым действиям.

export interface TemplateActions {
  [name: string]: (event: React.SyntheticEvent, arg: string) => void
}

export interface TemplateModels {
  [name: string]: {
    value: string
    onChange: (value: string) => void
  }
}

interface RenderContext {
  data: Record<string, unknown>
  actions?: TemplateActions
  models?: TemplateModels
  slots?: Record<string, ReactNode>
  t?: (key: string) => string
}

function valueOf(data: Record<string, unknown>, path: string): unknown {
  if (!path) return undefined
  let value: unknown = data
  for (const part of path.split('.')) {
    if (value == null || typeof value !== 'object') return undefined
    value = (value as Record<string, unknown>)[part]
  }
  return value
}

function truthy(value: unknown): boolean {
  if (Array.isArray(value)) return value.length > 0
  return Boolean(value)
}

function styleFromText(text: string): CSSProperties {
  const style: Record<string, string> = {}
  for (const chunk of text.split(';')) {
    const [rawKey, ...rawValue] = chunk.split(':')
    if (!rawKey || rawValue.length === 0) continue
    const key = rawKey.trim().replace(/-([a-z])/g, (_, char: string) => char.toUpperCase())
    style[key] = rawValue.join(':').trim()
  }
  return style as CSSProperties
}

function renderNode(node: Node, ctx: RenderContext, key: string): ReactNode {
  if (node.nodeType === Node.TEXT_NODE) {
    return node.textContent
  }
  if (node.nodeType !== Node.ELEMENT_NODE) return null
  const element = node as Element
  const tag = element.tagName.toLowerCase()
  if (tag === 'script' || tag === 'style') return null

  const condition = element.getAttribute('data-if')
  if (condition) {
    let expected = true
    let path = condition
    if (condition.startsWith('!')) {
      expected = false
      path = condition.slice(1)
    }
    if (truthy(valueOf(ctx.data, path)) !== expected) return null
  }

  const repeatPath = element.getAttribute('data-repeat')
  if (repeatPath) {
    const items = valueOf(ctx.data, repeatPath)
    if (!Array.isArray(items)) return null
    return items.map((item, index) => {
      const itemData = item && typeof item === 'object' && !Array.isArray(item)
        ? { ...ctx.data, ...(item as Record<string, unknown>), item, index }
        : { ...ctx.data, item, value: item, index }
      const clone = element.cloneNode(true) as Element
      clone.removeAttribute('data-repeat')
      // Стабильный key по id/key элемента: иначе при вставке или удалении
      // строки React переиспользует DOM соседней строки, и uncontrolled
      // input (имя метки/ящика) показывает чужое значение.
      const rawKey = item && typeof item === 'object' && !Array.isArray(item)
        ? (item as Record<string, unknown>).id ?? (item as Record<string, unknown>).key
        : undefined
      const itemKey = rawKey !== undefined && rawKey !== null ? String(rawKey) : String(index)
      return (
        <TemplateFragment
          key={key + '-' + itemKey}
          element={clone}
          ctx={{ ...ctx, data: itemData }}
          nodeKey={key + '-' + itemKey}
        />
      )
    })
  }

  const slotName = element.getAttribute('data-slot')
  const slotContent = slotName && ctx.slots && slotName in ctx.slots ? ctx.slots[slotName] : undefined

  const props: Record<string, unknown> = { key }
  for (const attr of Array.from(element.attributes)) {
    const name = attr.name
    if (name.startsWith('data-')) {
      if (name === 'data-href') {
        const href = valueOf(ctx.data, attr.value)
        if (typeof href === 'string') props.href = href
        continue
      }
      if (name === 'data-src') {
        const src = valueOf(ctx.data, attr.value)
        if (typeof src === 'string') props.src = src
        continue
      }
      if (name.startsWith('data-attr-')) continue
      const control = new Set([
        'data-field', 'data-if', 'data-repeat', 'data-action', 'data-action-arg',
        'data-action-arg-field', 'data-slot', 'data-i18n', 'data-model',
        'data-class-extra', 'data-class-if', 'data-class-field', 'data-icon',
        'data-icon-field', 'data-icon-size', 'data-icon-filled', 'data-icon-filled-field',
        'data-disabled-if', 'data-style-background-field', 'data-style-color-field', 'data-style-field', 'data-checked-field'
      ])
      if (!control.has(name)) {
        props[name] = attr.value
      }
      continue
    }
    if (name === 'class') {
      props.className = attr.value
    } else if (name === 'style') {
      props.style = styleFromText(attr.value)
    } else if (name === 'for') {
      props.htmlFor = attr.value
    } else if (name === 'autofocus' || name === 'autocomplete' || name === 'type' || name === 'placeholder' ||
      name === 'alt' || name === 'title' || name === 'href' || name === 'src' || name === 'target' ||
      name === 'rel' || name === 'aria-label' || name === 'role' || name === 'tabindex' ||
      name === 'maxlength' || name === 'minlength' || name === 'inputmode' ||
      name.startsWith('aria-') || name === 'viewBox' || name === 'fill' || name === 'viewbox' ||
      name === 'd' || name === 'stroke' || name === 'stroke-width' || name === 'stroke-linecap' ||
      name === 'stroke-linejoin' || name === 'cx' || name === 'cy' || name === 'r' || name === 'width' ||
      name === 'height' || name === 'x' || name === 'y' || name === 'points' || name === 'transform' ||
      name === 'id' || name === 'name' || name === 'value') {
      props[name] = attr.value
    }
  }

  const classField = element.getAttribute('data-class-field')
  if (classField) {
    const extra = valueOf(ctx.data, classField)
    if (typeof extra === 'string' && extra) {
      props.className = [(props.className as string | undefined) ?? '', extra].filter(Boolean).join(' ')
    }
  }
  const classExtra = element.getAttribute('data-class-extra')
  const classIf = element.getAttribute('data-class-if')
  if (classExtra && (!classIf || truthy(valueOf(ctx.data, classIf)))) {
    props.className = [(props.className as string | undefined) ?? '', classExtra].filter(Boolean).join(' ')
  }
  const backgroundField = element.getAttribute('data-style-background-field')
  if (backgroundField) {
    const color = valueOf(ctx.data, backgroundField)
    if (typeof color === 'string' && color) props.style = { ...(props.style as CSSProperties | undefined), background: color }
  }
  const colorField = element.getAttribute('data-style-color-field')
  if (colorField) {
    const color = valueOf(ctx.data, colorField)
    if (typeof color === 'string' && color) props.style = { ...(props.style as CSSProperties | undefined), color }
  }
  const styleField = element.getAttribute('data-style-field')
  if (styleField) {
    const extra = valueOf(ctx.data, styleField)
    if (extra && typeof extra === 'object') {
      props.style = { ...(props.style as CSSProperties | undefined), ...(extra as CSSProperties) }
    }
  }
  const disabledIf = element.getAttribute('data-disabled-if')
  if (disabledIf) props.disabled = truthy(valueOf(ctx.data, disabledIf))

  for (const attr of Array.from(element.attributes)) {
    if (attr.name.startsWith('data-attr-')) {
      const target = attr.name.slice('data-attr-'.length)
      const value = valueOf(ctx.data, attr.value)
      if (value != null) props[target] = String(value)
    }
  }
  const checkedField = element.getAttribute('data-checked-field')
  if (checkedField && tag === 'input') {
    props.checked = truthy(valueOf(ctx.data, checkedField))
  }

  const model = element.getAttribute('data-model')
  if (model && ctx.models && ctx.models[model] && (tag === 'input' || tag === 'textarea' || tag === 'select')) {
    const binding = ctx.models[model]
    const inputType = element.getAttribute('type')
    if (inputType === 'checkbox') {
      props.checked = Boolean(valueOf(ctx.data, model) ?? false)
      props.onChange = (event: React.ChangeEvent<HTMLInputElement>) => binding.onChange(event.target.checked ? 'true' : 'false')
    } else {
      props.value = binding.value
      props.onChange = (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>) => binding.onChange(event.target.value)
    }
  }

  const argField = element.getAttribute('data-action-arg-field')
  const actionArg = () => argField ? String(valueOf(ctx.data, argField) ?? '') : (element.getAttribute('data-action-arg') ?? '')
  const actionName = element.getAttribute('data-action')
  if (actionName && ctx.actions && ctx.actions[actionName]) {
    const handler = ctx.actions[actionName]
    const arg = actionArg()
    if (tag === 'form') {
      props.onSubmit = (event: React.FormEvent) => handler(event, arg)
    } else {
      props.onClick = (event: React.MouseEvent) => handler(event, arg)
    }
  }
  for (const [attrName, propName] of [['data-change-action', 'onChange'], ['data-blur-action', 'onBlur'], ['data-input-action', 'onInput']] as const) {
    const name = element.getAttribute(attrName)
    if (name && ctx.actions && ctx.actions[name]) {
      const handler = ctx.actions[name]
      const arg = actionArg()
      props[propName] = (event: React.SyntheticEvent) => handler(event, arg)
    }
  }
  const valueField = element.getAttribute('data-value-field')
  if (valueField) {
    const value = valueOf(ctx.data, valueField)
    if (value != null) props.value = String(value)
  }
  const defaultValueField = element.getAttribute('data-default-value-field')
  if (defaultValueField) {
    const value = valueOf(ctx.data, defaultValueField)
    if (value != null) props.defaultValue = String(value)
  }

  const iconField = element.getAttribute('data-icon-field')
  const iconName = iconField ? String(valueOf(ctx.data, iconField) ?? '') : element.getAttribute('data-icon')
  if (iconName) {
    const size = Number(element.getAttribute('data-icon-size') ?? 16)
    return createElement(Icon, {
      key,
      name: iconName as IconName,
      size,
      className: props.className as string | undefined,
      filled: element.hasAttribute('data-icon-filled') || truthy(valueOf(ctx.data, element.getAttribute('data-icon-filled-field') ?? ''))
    })
  }

  const field = element.getAttribute('data-field')
  if (field) {
    const value = valueOf(ctx.data, field)
    return createElement(tag, props, value == null ? '' : String(value))
  }
  const i18nKey = element.getAttribute('data-i18n')
  if (i18nKey) {
    return createElement(tag, props, ctx.t ? ctx.t(i18nKey) : i18nKey)
  }

  if (slotContent !== undefined) {
    return createElement(tag, props, slotContent)
  }
  const children: ReactNode[] = []
  Array.from(element.childNodes).forEach((child, index) => {
    const rendered = renderNode(child, ctx, key + '-' + index)
    if (rendered != null) children.push(rendered)
  })
  return createElement(tag, props, ...children)
}

function TemplateFragment({ element, ctx, nodeKey }: { element: Element; ctx: RenderContext; nodeKey: string }) {
  return <>{renderNode(element, ctx, nodeKey)}</>
}

export interface ThemeTemplateProps {
  html: string
  data: Record<string, unknown>
  actions?: TemplateActions
  models?: TemplateModels
  slots?: Record<string, ReactNode>
  t?: (key: string) => string
}

/** Рендерит HTML-шаблон темы в React-дерево. */
export function ThemeTemplate({ html, data, actions, models, slots, t }: ThemeTemplateProps) {
  const nodes = useMemo(() => {
    if (!html) return []
    const parsed = new DOMParser().parseFromString(html, 'text/html')
    const ctx: RenderContext = { data, actions, models, slots, t }
    const out: ReactNode[] = []
    Array.from(parsed.body.childNodes).forEach((node, index) => {
      const rendered = renderNode(node, ctx, 'n' + index)
      if (rendered != null) out.push(rendered)
    })
    return out
  }, [html, data, actions, models, slots, t])
  return <>{nodes}</>
}
