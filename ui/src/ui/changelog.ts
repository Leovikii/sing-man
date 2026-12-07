import { marked } from 'marked'

export function httpURL(value: string) {
  try {
    const url = new URL(value)
    if ((url.protocol === 'http:' || url.protocol === 'https:') && !url.username && !url.password) return url
  } catch {
    return undefined
  }
}

function escapeHtml(value: string) {
  return value.replace(/[&<>"']/g, (character) => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;',
  })[character] ?? character)
}

// ponytail: cover common release-note aliases; use a maintained mapping if broader GitHub emoji compatibility is needed.
const releaseEmoji: Record<string, string> = {
  memo: '📝', pencil: '📝', rocket: '🚀', bug: '🐛', warning: '⚠️',
  sparkles: '✨', tada: '🎉', white_check_mark: '✅', fire: '🔥',
}
const releaseTags = new Set('a blockquote br code del em h1 h2 h3 h4 h5 h6 hr li ol p pre strong table tbody td th thead tr ul'.split(' '))

export function renderChangelog(value: string) {
  const renderer = new marked.Renderer()
  renderer.html = ({ text }) => escapeHtml(text)
  renderer.link = function ({ href, tokens }) {
    const label = this.parser.parseInline(tokens)
    const url = httpURL(href)
    return url ? `<a href="${escapeHtml(url.href)}">${label}</a>` : label
  }
  renderer.image = ({ text }) => escapeHtml(text)
  const markup = marked.parse(value, { renderer, async: false, walkTokens(token) {
    if (token.type === 'text') {
      token.text = token.text.replace(/:([a-z_]+):/g, (original: string, name: string) => Object.hasOwn(releaseEmoji, name) ? releaseEmoji[name] : original)
    }
  } })
  const document = new DOMParser().parseFromString(markup, 'text/html')
  const { body } = document
  for (const element of body.querySelectorAll('*')) {
    if (element.namespaceURI !== 'http://www.w3.org/1999/xhtml' || !releaseTags.has(element.localName)) {
      element.replaceWith(document.createTextNode(element.textContent ?? ''))
      continue
    }
    const href = element.localName === 'a' && httpURL(element.getAttribute('href') ?? '')
    for (const attr of [...element.attributes]) element.removeAttribute(attr.name)
    if (href) {
      element.setAttribute('href', href.href)
      element.setAttribute('target', '_blank')
      element.setAttribute('rel', 'noopener noreferrer')
    }
  }
  return body.innerHTML
}
