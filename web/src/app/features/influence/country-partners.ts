export interface CountryPartner {
  id: string;
  name: string;
  shop: string;
  contact: boolean;
  notified: boolean;
  notifiedAt?: string;
}

export function notifiedCount(partners: readonly CountryPartner[]): number {
  return partners.filter(partner => partner.notified).length;
}
