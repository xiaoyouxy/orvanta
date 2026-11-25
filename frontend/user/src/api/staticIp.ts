import { userApi } from './client'
import type { ApiResponse } from './client'
import type {
    CreateStaticIPRenewOrderPayload,
    StaticIPInstanceData,
    StaticIPListParams,
    StaticIPRenewOrderData,
} from './types'

export const staticIPAPI = {
    list: (params?: StaticIPListParams): Promise<{ data: ApiResponse<StaticIPInstanceData[]> }> =>
        userApi.get('/static-ips', { params }),
    detail: (id: number): Promise<{ data: ApiResponse<StaticIPInstanceData> }> =>
        userApi.get(`/static-ips/${id}`),
    sync: (id: number): Promise<{ data: ApiResponse<StaticIPInstanceData> }> =>
        userApi.post(`/static-ips/${id}/sync`),
    createRenewOrder: (
        payload: CreateStaticIPRenewOrderPayload,
    ): Promise<{ data: ApiResponse<StaticIPRenewOrderData> }> =>
        userApi.post('/static-ips/renew-orders', payload),
}
