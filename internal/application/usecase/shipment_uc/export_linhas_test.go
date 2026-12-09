package shipment_uc

import (
	"context"
	"errors"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/shipment/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/shipment/repository"
	romaneioExport "github.com/FelipePn10/panossoerp/internal/infrastructure/export/romaneio"
)

type romaneioFixo struct {
	repository.ShipmentRepository
	s *entity.Shipment
}

func (r romaneioFixo) GetByCode(context.Context, int64) (*entity.Shipment, error) { return r.s, nil }

type pedidoFixo struct {
	RomaneioEnricher
	so *SalesOrderHeader
}

func (pedidoFixo) GetEnterprise(context.Context) (romaneioExport.CompanyInfo, error) {
	return romaneioExport.CompanyInfo{}, nil
}
func (pedidoFixo) GetBranding(context.Context) ([]byte, string, error) { return nil, "", nil }
func (pedidoFixo) GetItemDetails(context.Context, int64) (romaneioExport.RomaneioItem, error) {
	return romaneioExport.RomaneioItem{}, errors.New("sem cadastro")
}
func (p pedidoFixo) GetSalesOrder(context.Context, int64) (*SalesOrderHeader, error) {
	return p.so, nil
}

// QA-061 (09/12/2026): o romaneio casava a linha com a do pedido pela
// posição; romaneio parcial imprimia o preço de outro item.
func TestRomaneioCasaLinhaDoPedidoPeloCodigo(t *testing.T) {
	d := decimal.NewFromInt
	ref := entity.ShipmentRefSalesOrder
	pedido, linha2 := int64(10), int64(202)
	s := &entity.Shipment{Code: 1, ReferenceType: &ref, SalesOrderCode: &pedido,
		Items: []*entity.ShipmentItem{{Sequence: 1, ItemCode: 2, SalesOrderItemCode: &linha2, Quantity: d(2)}}}
	so := &SalesOrderHeader{Code: pedido, Items: []SalesOrderItemHeader{
		{LineCode: 201, ItemCode: 1, RequestedQty: d(1), UnitPrice: d(999), TotalGross: d(999)},
		{LineCode: 202, ItemCode: 2, RequestedQty: d(4), UnitPrice: d(10), TotalGross: d(40), UnitWeightNet: d(3)},
	}}
	uc := &ShipmentExportUseCase{ShipmentRepo: romaneioFixo{s: s}, Enricher: pedidoFixo{so: so}}
	got, err := uc.buildRomaneioData(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	it := got.Items[0]
	if it.UnitPrice != 10 || it.TotalPrice != 20 || it.WeightNet != 6 {
		t.Fatalf("linha do romaneio com dados de outra linha do pedido: %+v", it)
	}
}
