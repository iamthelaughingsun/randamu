package store

import "context"

func (s *Store) SetModelPrice(ctx context.Context, model string, input, output float64) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO model_prices (model,input_usd,output_usd) VALUES ($1,$2,$3)
		ON CONFLICT (model) DO UPDATE SET input_usd=excluded.input_usd, output_usd=excluded.output_usd`, model, input, output)
	return mapError(err)
}

func (s *Store) DeleteModelPrice(ctx context.Context, model string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM model_prices WHERE model=$1`, model)
	return mapError(err)
}
