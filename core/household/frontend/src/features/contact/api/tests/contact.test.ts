import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import type { ContactPayload } from '@/shared/types'
import {
  createContact,
  createContactCategory,
  deleteContact,
  deleteContactCategory,
  fetchContactCategories,
  fetchContacts,
  updateContact,
  updateContactCategory,
} from '../contact'

const HOUSEHOLD = 'hh-1'

const payload: ContactPayload = {
  category_id: 'cat-1',
  name: 'Plumber',
  phone: '+49 30 123456',
  email: 'plumber@example.test',
  address: 'Main Street 1',
  latitude: null,
  longitude: null,
  description: '',
  links: [],
  icon: 'wrench',
  avatar_url: '',
}

const category = { name: 'Trades', icon: 'hammer', color: '#3eb1ff' }

interface SentRequest {
  method: string
  path: string
  body: unknown
}

/** Reads what the client sent, whether it called fetch with a Request or with (url, init). */
async function sentRequest(call: unknown[]): Promise<SentRequest> {
  const [input, init] = call as [RequestInfo | URL, RequestInit | undefined]
  const request = input instanceof Request ? input : new Request(new URL(String(input), 'http://localhost'), init)
  const text = await request.clone().text()
  return {
    method: request.method,
    path: new URL(request.url).pathname,
    body: text ? JSON.parse(text) : undefined,
  }
}

describe('contact API', () => {
  let fetchSpy: ReturnType<typeof vi.fn>

  beforeEach(() => {
    fetchSpy = vi.fn().mockImplementation(
      async () => new Response(JSON.stringify({ id: 'x' }), { status: 200, headers: { 'Content-Type': 'application/json' } }),
    )
    vi.stubGlobal('fetch', fetchSpy)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each([
    ['fetchContactCategories', () => fetchContactCategories(HOUSEHOLD), 'GET', '/contact-categories', undefined],
    ['createContactCategory', () => createContactCategory(HOUSEHOLD, category), 'POST', '/contact-categories', category],
    ['updateContactCategory', () => updateContactCategory(HOUSEHOLD, 'cat-1', category), 'PUT', '/contact-categories/cat-1', category],
    ['deleteContactCategory', () => deleteContactCategory(HOUSEHOLD, 'cat-1'), 'DELETE', '/contact-categories/cat-1', undefined],
    ['fetchContacts', () => fetchContacts(HOUSEHOLD), 'GET', '/contacts', undefined],
    ['createContact', () => createContact(HOUSEHOLD, payload), 'POST', '/contacts', payload],
    ['updateContact', () => updateContact(HOUSEHOLD, 'c-1', payload), 'PUT', '/contacts/c-1', payload],
    ['deleteContact', () => deleteContact(HOUSEHOLD, 'c-1'), 'DELETE', '/contacts/c-1', undefined],
  ])('%s sends %s to the household-scoped path', async (_name, call, method, suffix, body) => {
    await call()
    expect(fetchSpy).toHaveBeenCalledTimes(1)
    const sent = await sentRequest(fetchSpy.mock.calls[0])
    expect(sent.method).toBe(method)
    expect(sent.path).toBe(`/api/v1/households/${HOUSEHOLD}${suffix}`)
    expect(sent.body).toEqual(body)
  })

  it('returns the parsed JSON body', async () => {
    fetchSpy.mockImplementationOnce(
      async () => new Response(JSON.stringify([{ id: 'c-1', name: 'Plumber' }]), { status: 200, headers: { 'Content-Type': 'application/json' } }),
    )
    await expect(fetchContacts(HOUSEHOLD)).resolves.toEqual([{ id: 'c-1', name: 'Plumber' }])
  })
})
