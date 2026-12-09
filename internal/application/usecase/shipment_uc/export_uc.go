package shipment_uc

import (
	"context"
	"fmt"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"

	"github.com/FelipePn10/panossoerp/internal/domain/shipment/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/shipment/repository"
	romaneioExport "github.com/FelipePn10/panossoerp/internal/infrastructure/export/romaneio"
)

type ShipmentExportUseCase struct {
	ShipmentRepo repository.ShipmentRepository
	Enricher     RomaneioEnricher
}

type RomaneioEnricher interface {
	GetEnterprise(ctx context.Context) (romaneioExport.CompanyInfo, error)
	GetBranding(ctx context.Context) (logo []byte, brandColorHex string, err error)
	GetCustomer(ctx context.Context, customerCode int64) (romaneioExport.CompanyInfo, error)
	GetSupplier(ctx context.Context, supplierCode int64) (romaneioExport.CompanyInfo, error)
	// GetCarrier: a transportadora (shipping_carriers), não o portador de cobrança.
	GetCarrier(ctx context.Context, shippingCarrierID int64) (romaneioExport.CarrierInfo, error)
	GetItemDetails(ctx context.Context, itemCode int64) (romaneioExport.RomaneioItem, error)
	GetSalesOrder(ctx context.Context, code int64) (*SalesOrderHeader, error)
	GetPurchaseOrder(ctx context.Context, code int64) (*PurchaseOrderHeader, error)
	GetProductionOrder(ctx context.Context, code int64) (*ProductionOrderHeader, error)
}

func (uc *ShipmentExportUseCase) GeneratePDF(ctx context.Context, shipmentCode int64) ([]byte, error) {
	data, err := uc.buildRomaneioData(ctx, shipmentCode)
	if err != nil {
		return nil, err
	}
	return romaneioExport.GenerateRomaneioPDF(data)
}

func (uc *ShipmentExportUseCase) GenerateXLSX(ctx context.Context, shipmentCode int64) ([]byte, error) {
	data, err := uc.buildRomaneioData(ctx, shipmentCode)
	if err != nil {
		return nil, err
	}
	return romaneioExport.GenerateRomaneioXLSX(data)
}

func (uc *ShipmentExportUseCase) buildRomaneioData(ctx context.Context, shipmentCode int64) (*romaneioExport.RomaneioData, error) {
	s, err := uc.ShipmentRepo.GetByCode(ctx, shipmentCode)
	if err != nil {
		return nil, err
	}

	d := &romaneioExport.RomaneioData{
		Title:        "ROMANEIO DE EXPEDICAO",
		Code:         s.Code,
		Date:         s.CreatedAt,
		Status:       string(s.Status),
		Notes:        strOrEmpty(s.Notes),
		TotalVolumes: s.TotalVolumes,
		TotalWeight:  s.TotalGrossWeight.InexactFloat64(),
		GeneratedAt:  time.Now(),
		Seals:        strOrEmpty(s.Seals),
		Volumes:      mapRomaneioVolumes(s.Volumes),
	}
	if s.NFeNumber != nil {
		d.NFeNumber = *s.NFeNumber
	}
	d.NFeKey = strOrEmpty(s.NFeKey)

	if s.ReferenceType != nil {
		d.ReferenceType = string(*s.ReferenceType)
		switch *s.ReferenceType {
		case entity.ShipmentRefSalesOrder:
			if s.SalesOrderCode != nil {
				d.ReferenceCode = *s.SalesOrderCode
			}
		case entity.ShipmentRefPurchaseOrder:
			if s.PurchaseOrderCode != nil {
				d.ReferenceCode = *s.PurchaseOrderCode
			}
		case entity.ShipmentRefProductionOrder:
			if s.ProductionOrderCode != nil {
				d.ReferenceCode = *s.ProductionOrderCode
			}
		}
	}

	if uc.Enricher != nil {
		ent, err := uc.Enricher.GetEnterprise(ctx)
		if ok, err := opcional(err, "a empresa"); err != nil {
			return nil, err
		} else if ok {
			d.Enterprise = ent
		}

		logo, color, err := uc.Enricher.GetBranding(ctx)
		if ok, err := opcional(err, "a identidade visual"); err != nil {
			return nil, err
		} else if ok {
			d.Logo = logo
			d.BrandColorHex = color
		}

		if s.ShippingCarrierID != nil {
			carrier, err := uc.Enricher.GetCarrier(ctx, *s.ShippingCarrierID)
			if ok, err := opcional(err, "a transportadora"); err != nil {
				return nil, err
			} else if ok {
				d.Carrier = carrier
			}
		}

		d.TransportInfo.VolumeQuantity = float64(s.TotalVolumes)
		d.TransportInfo.NetWeight = s.TotalNetWeight.InexactFloat64()
		d.TransportInfo.GrossWeight = s.TotalGrossWeight.InexactFloat64()
		d.TransportInfo.VolumeType = "UN"

		for _, it := range s.Items {
			rit, err := uc.Enricher.GetItemDetails(ctx, it.ItemCode)
			if err != nil {
				rit = romaneioExport.RomaneioItem{
					Sequence:    it.Sequence,
					ItemCode:    it.ItemCode,
					Description: fmt.Sprintf("Item %d", it.ItemCode),
					Quantity:    it.Quantity.InexactFloat64(),
					Unit:        "UN",
				}
			} else {
				rit.Sequence = it.Sequence
				rit.Quantity = it.Quantity.InexactFloat64()
			}
			d.Items = append(d.Items, rit)
		}

		if s.ReferenceType != nil {
			switch *s.ReferenceType {
			case entity.ShipmentRefSalesOrder:
				if s.SalesOrderCode != nil {
					so, err := uc.Enricher.GetSalesOrder(ctx, *s.SalesOrderCode)
					if ok, err := opcional(err, "o pedido de venda"); err != nil {
						return nil, err
					} else if ok {
						if so.CustomerCode != nil {
							cust, err := uc.Enricher.GetCustomer(ctx, *so.CustomerCode)
							if ok, err := opcional(err, "o cliente"); err != nil {
								return nil, err
							} else if ok {
								d.Destinatario = cust
							}
						}
						d.TotalGross = so.TotalGross.InexactFloat64()
						d.TotalNet = so.TotalNet.InexactFloat64()
						// A linha do romaneio casa com a do pedido pelo código da linha
						// (ou pelo item), não pela posição: romaneio parcial ou de outra
						// ordem trocava preço e imposto entre itens.
						porCodigo := map[int64]int{}
						for j, si := range so.Items {
							porCodigo[si.LineCode] = j
						}
						for i, it := range s.Items {
							j, ok := -1, false
							if it.SalesOrderItemCode != nil {
								j, ok = porCodigo[*it.SalesOrderItemCode]
							}
							for k := 0; !ok && k < len(so.Items); k++ {
								if so.Items[k].ItemCode == it.ItemCode {
									j, ok = k, true
								}
							}
							if !ok || i >= len(d.Items) {
								continue
							}
							si := so.Items[j]
							d.Items[i].UnitPrice = si.UnitPrice.InexactFloat64()
							// Valor e peso da quantidade EXPEDIDA, não da linha inteira do pedido.
							if si.RequestedQty.IsPositive() {
								d.Items[i].TotalPrice = si.TotalGross.Mul(it.Quantity).Div(si.RequestedQty).InexactFloat64()
							}
							d.Items[i].ICMSPct = si.ICMSPct.InexactFloat64()
							d.Items[i].IPIPct = si.IPIPct.InexactFloat64()
							d.Items[i].PISPct = si.PISPct.InexactFloat64()
							d.Items[i].COFINSPct = si.COFINSPct.InexactFloat64()
							d.Items[i].STPct = si.STPct.InexactFloat64()
							d.Items[i].WeightNet = si.UnitWeightNet.Mul(it.Quantity).InexactFloat64()
							d.Items[i].WeightGross = si.UnitWeightGross.Mul(it.Quantity).InexactFloat64()
						}
					}
				}
			case entity.ShipmentRefPurchaseOrder:
				if s.PurchaseOrderCode != nil {
					po, err := uc.Enricher.GetPurchaseOrder(ctx, *s.PurchaseOrderCode)
					if ok, err := opcional(err, "o pedido de compra"); err != nil {
						return nil, err
					} else if ok {
						if po.SupplierCode != nil {
							sup, err := uc.Enricher.GetSupplier(ctx, *po.SupplierCode)
							if ok, err := opcional(err, "o fornecedor"); err != nil {
								return nil, err
							} else if ok {
								d.Destinatario = sup
							}
						}
						for i, it := range s.Items {
							for _, pi := range po.Items {
								if pi.ItemCode != it.ItemCode || i >= len(d.Items) {
									continue
								}
								d.Items[i].UnitPrice = pi.UnitPrice.InexactFloat64()
								d.Items[i].TotalPrice = pi.UnitPrice.Mul(it.Quantity).InexactFloat64()
								d.Items[i].ICMSPct = pi.ICMSPct.InexactFloat64()
								d.Items[i].IPIPct = pi.IPIPct.InexactFloat64()
								d.Items[i].STPct = pi.ICMSSTPct.InexactFloat64()
								break
							}
						}
					}
				}
			case entity.ShipmentRefProductionOrder:
				if s.ProductionOrderCode != nil {
					po, err := uc.Enricher.GetProductionOrder(ctx, *s.ProductionOrderCode)
					if ok, err := opcional(err, "a ordem de produção"); err != nil {
						return nil, err
					} else if ok {
						d.ReferenceCode = po.Code
					}
				}
			}
		}
	}

	// Persisted trip/transport data is authoritative over master-data defaults.
	applyShipmentTransport(d, s)

	if d.Enterprise.Name == "" {
		d.Enterprise = romaneioExport.CompanyInfo{
			Name:    "Empresa",
			CNPJCPF: "00.000.000/0000-00",
		}
	}

	d.Subtitle = fmt.Sprintf("Romaneio No %d", d.Code)

	return d, nil
}

// applyShipmentTransport overlays the trip data persisted on the shipment (plate,
// driver, ANTT, freight modality/value, insurance, estimated delivery) onto the
// romaneio document.
func applyShipmentTransport(d *romaneioExport.RomaneioData, s *entity.Shipment) {
	if s.VehiclePlate != nil {
		d.Carrier.Plate = *s.VehiclePlate
	}
	if s.DriverName != nil {
		d.Carrier.Driver = *s.DriverName
	}
	if s.ANTTCode != nil {
		d.Carrier.ANTT = *s.ANTTCode
	}
	if s.FreightModality != nil {
		d.Carrier.FreightType = *s.FreightModality
		d.TransportInfo.FreightType = *s.FreightModality
	}
	if s.FreightValue.IsPositive() {
		d.TransportInfo.FreightValue = s.FreightValue.InexactFloat64()
	}
	if s.InsuranceValue.IsPositive() {
		d.TransportInfo.InsuranceValue = s.InsuranceValue.InexactFloat64()
	}
	if s.EstimatedDelivery != nil {
		d.TransportInfo.EstimatedDelivery = s.EstimatedDelivery.Format("02/01/2006")
	}
}

func mapRomaneioVolumes(vols []*entity.ShipmentVolume) []romaneioExport.RomaneioVolume {
	out := make([]romaneioExport.RomaneioVolume, 0, len(vols))
	for _, v := range vols {
		out = append(out, romaneioExport.RomaneioVolume{
			Number:      v.VolumeNumber,
			PackageType: v.PackageType,
			NetWeight:   v.NetWeight.InexactFloat64(),
			GrossWeight: v.GrossWeight.InexactFloat64(),
			LengthCm:    v.LengthCm.InexactFloat64(),
			WidthCm:     v.WidthCm.InexactFloat64(),
			HeightCm:    v.HeightCm.InexactFloat64(),
			CubageM3:    v.CubageM3.InexactFloat64(),
			Marking:     strOrEmpty(v.Marking),
			Contents:    strOrEmpty(v.Contents),
		})
	}
	return out
}

func strOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// opcional: o que não existe mais (cliente, transportadora…) só deixa o campo do
// romaneio em branco; falha de leitura é erro — antes o PDF saía sem
// destinatário ou sem preços, e ninguém sabia por quê.
func opcional(err error, oque string) (bool, error) {
	if err == nil {
		return true, nil
	}
	if errorsuc.EhNaoEncontrado(err) {
		return false, nil
	}
	return false, fmt.Errorf("lendo %s para o romaneio: %w", oque, err)
}
